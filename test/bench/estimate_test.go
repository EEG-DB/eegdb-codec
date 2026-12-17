package bench_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"math"
	"os"
	"sort"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/strategy"
	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

type estimateRow struct {
	Channel                 string
	Rate                    float64
	Seconds, Start, Samples int
	PlanNS, CompetitionNS   int64
	Selected                string
	Candidates              []candidateRow
}
type candidateRow struct {
	Family, Wire               string
	Estimated, Actual, Attempt int
}

type estimateTotals struct {
	count, absolute, actual, top1, top2, selected, best int
}

func (t *estimateTotals) add(r estimateRow) {
	ranked := r.Candidates
	sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].Estimated < ranked[j].Estimated })
	best := ranked[0].Actual
	for _, c := range ranked {
		best = min(best, c.Actual)
		if c.Family == r.Selected {
			t.selected += c.Actual
		}
	}
	t.count++
	t.absolute += max(ranked[0].Estimated-ranked[0].Actual, ranked[0].Actual-ranked[0].Estimated)
	t.actual += ranked[0].Actual
	t.best += best
	if ranked[0].Actual == best {
		t.top1++
		t.top2++
	} else if len(ranked) > 1 && ranked[1].Actual == best {
		t.top2++
	}
}

// BenchmarkEstimateAccuracy measures decision quality. ns/op includes
// exhaustive encoding and round trips, so it is not production throughput.
func BenchmarkEstimateAccuracy(b *testing.B) {
	data := inputs(b)
	var out *json.Encoder
	if path := os.Getenv("EEGDB_ESTIMATE_JSONL"); path != "" {
		f, err := os.Create(path)
		if err != nil {
			b.Fatal(err)
		}
		buf := bufio.NewWriter(f)
		defer func() {
			if err := buf.Flush(); err != nil {
				b.Error(err)
			}
			if err := f.Close(); err != nil {
				b.Error(err)
			}
		}()
		out = json.NewEncoder(buf)
	}
	for i := 0; i < b.N; i++ {
		var totals estimateTotals
		for _, in := range data {
			switch x := in.values.(type) {
			case []int16:
				auditChannel(b, in, x, codec.DecodeInt16SamplesRange, &totals, out)
			case []int32:
				auditChannel(b, in, x, codec.DecodeInt32SamplesRange, &totals, out)
			}
		}
		if totals.count == 0 {
			b.Fatal("no integer windows")
		}
		b.ReportMetric(float64(totals.count), "windows")
		b.ReportMetric(100*float64(totals.absolute)/float64(totals.actual), "wape-pct")
		b.ReportMetric(100*float64(totals.top1)/float64(totals.count), "top1-pct")
		b.ReportMetric(100*float64(totals.top2)/float64(totals.count), "top2-pct")
		b.ReportMetric(100*float64(totals.selected-totals.best)/float64(totals.best), "loss-pct")
		out = nil
	}
}

func auditChannel[T int16 | int32](b *testing.B, in input, x []T, decode func([]byte, wire.Algo, int, int, int) ([]T, error), totals *estimateTotals, out *json.Encoder) {
	for _, sec := range []int{1, 10, 30} {
		n := max(1, int(math.Round(in.rate*float64(sec))))
		if n > len(x) {
			continue
		}
		last := -1
		for _, start := range []int{0, (len(x) - n) / 2, len(x) - n} {
			if start == last {
				continue
			}
			last = start
			samples := x[start : start+n]
			a, err := strategy.AuditEstimates(samples, in.rate, 1, strategy.SelectionBalanced)
			if err != nil {
				b.Fatalf("%s start=%d n=%d: %v", in.name, start, n, err)
			}
			r := estimateRow{Channel: in.name, Rate: in.rate, Seconds: sec, Start: start, Samples: n, PlanNS: a.Planning.Nanoseconds(), CompetitionNS: a.Competition.Nanoseconds(), Selected: a.Selected.String()}
			for _, c := range a.Candidates {
				values, err := decode(c.Payload, c.Wire, n, 0, n)
				if err != nil {
					b.Fatalf("%s %s: %v", in.name, c.Family, err)
				}
				equalSamples(b, values, samples)
				r.Candidates = append(r.Candidates, candidateRow{c.Family.String(), c.Wire.String(), c.Estimated, len(c.Payload), c.Attempt})
			}
			totals.add(r)
			if out != nil {
				if err := out.Encode(r); err != nil {
					b.Fatal(err)
				}
			}
		}
	}
}

func TestEstimateRankingAndTies(t *testing.T) {
	var totals estimateTotals
	totals.add(estimateRow{Selected: "raw", Candidates: []candidateRow{
		{Family: "raw", Estimated: 100, Actual: 100},
		{Family: "a", Estimated: 80, Actual: 95},
		{Family: "b", Estimated: 90, Actual: 85},
	}})
	totals.add(estimateRow{Selected: "a", Candidates: []candidateRow{
		{Family: "a", Estimated: 90, Actual: 100}, {Family: "b", Estimated: 100, Actual: 100},
	}})
	if totals != (estimateTotals{count: 2, absolute: 25, actual: 195, top1: 1, top2: 2, selected: 200, best: 185}) {
		t.Fatal(totals)
	}
}

func TestAuditMatchesColdSelector(t *testing.T) {
	for _, in := range inputs(t) {
		switch x := in.values.(type) {
		case []int16:
			s := codec.NewAdaptiveSelector(1, codec.BlockCodecBalanced)
			selected, err := s.EncodeInt16(0, x, in.rate)
			if err != nil {
				t.Fatal(err)
			}
			compareCold(t, x, in.rate, selected)
		case []int32:
			s := codec.NewAdaptiveSelector(1, codec.BlockCodecBalanced)
			selected, err := s.EncodeInt24(0, x, in.rate)
			if err != nil {
				t.Fatal(err)
			}
			compareCold(t, x, in.rate, selected)
		}
	}
}

func compareCold[T int16 | int32](t *testing.T, x []T, rate float64, winner codec.AdaptiveEncoding) {
	a, err := strategy.AuditEstimates(x, rate, 1, strategy.SelectionBalanced)
	if err != nil {
		t.Fatal(err)
	}
	family, size := codec.EstimateBalancedPCM(x, rate, 1)
	best := a.Candidates[0]
	for _, c := range a.Candidates[1:] {
		if c.Estimated < best.Estimated {
			best = c
		}
	}
	if family != best.Family || size != best.Estimated {
		t.Fatalf("public estimate differs from candidate ranking: %s/%d vs %s/%d", family, size, best.Family, best.Estimated)
	}
	for _, c := range a.Candidates {
		if c.Family == a.Selected && a.Selected == winner.PlannedAlgo && c.Wire == winner.Algo && c.Estimated == winner.EstimatedBytes && bytes.Equal(c.Payload, winner.Payload) {
			return
		}
	}
	t.Fatalf("audit chose %s, cold selector chose %s (%d bytes)", a.Selected, winner.PlannedAlgo, len(winner.Payload))
}
