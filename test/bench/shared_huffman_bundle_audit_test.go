package bench_test

import (
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// A single aligned channel group owns this state. All selection comparisons
// include archive framing. Cache entries store an algorithm, never a payload.
type hxaBundleAudit struct {
	algo                                               wire.Algo
	remaining, budget, samples, channels, sourceBits   int
	ratio                                              float64
	audits, reuses, encodes, skipped, consecutiveSkips int
}

// Reused models have already paid their transmission cost. If their actual
// payload beats the last observed bundle ratio by 5%, avoid that bundle until
// an audit. At most eight consecutive windows may skip; this is a heuristic,
// not a bound on an unencoded bundle's size.
func (a *hxaBundleAudit) skipForReusedModel(scalar, mixed []hxaRecord) bool {
	budget := hxaSize(scalar)
	if a.remaining <= 0 || a.algo == wire.AlgoNone || a.samples != int(scalar[0].count) || a.channels != len(scalar) || a.sourceBits != int(scalar[0].sourceBits) || a.budget <= 0 {
		return false
	}
	if absHXA(budget-a.budget)*100 > a.budget*5 {
		return false
	}
	if float64(hxaSize(mixed)) >= float64(budget)*a.ratio*0.95 {
		return false
	}
	a.skipped++
	a.consecutiveSkips++
	a.remaining--
	if a.consecutiveSkips >= 8 {
		a.remaining = 0
	}
	return true
}

func (a *hxaBundleAudit) choose(scalar []hxaRecord, encode func(wire.Algo) (hxaRecord, error)) ([]hxaRecord, error) {
	a.consecutiveSkips = 0
	budget := hxaSize(scalar)
	audit := a.remaining <= 0 || a.samples != int(scalar[0].count) || a.channels != len(scalar) || a.sourceBits != int(scalar[0].sourceBits)
	if a.budget > 0 && absHXA(budget-a.budget)*100 > a.budget*5 {
		audit = true
	}
	tried := make(map[wire.Algo]hxaRecord)
	get := func(algo wire.Algo) (hxaRecord, error) {
		if r, ok := tried[algo]; ok {
			return r, nil
		}
		a.encodes++
		r, err := encode(algo)
		if err == nil {
			tried[algo] = r
		}
		return r, err
	}
	if !audit && a.algo != wire.AlgoNone {
		r, err := get(a.algo)
		if err != nil {
			return nil, err
		}
		ratio := float64(hxaSize([]hxaRecord{r})) / float64(budget)
		// Audit on changed observed benefit, not only on signal amplitude.
		if ratio >= 1 || ratio-a.ratio > 0.03 || a.ratio-ratio > 0.03 {
			audit = true
		} else {
			a.remaining--
			a.reuses++
			return []hxaRecord{r}, nil
		}
	}
	if !audit {
		a.remaining--
		a.reuses++
		return scalar, nil
	}
	a.audits++
	best := scalar
	bestBytes := budget
	secondBytes := int(^uint(0) >> 1)
	winner := wire.AlgoNone
	for _, algo := range []wire.Algo{wire.AlgoMultiChannelRice, wire.AlgoGraphRice, wire.AlgoMultiChannelFLAC} {
		if algo == wire.AlgoMultiChannelFLAC && len(scalar) > 8 {
			continue
		}
		r, err := get(algo)
		if err != nil {
			return nil, err
		}
		size := hxaSize([]hxaRecord{r})
		if size < bestBytes {
			secondBytes = bestBytes
			bestBytes = size
			best = []hxaRecord{r}
			winner = algo
		} else if size < secondBytes {
			secondBytes = size
		}
	}
	a.algo, a.budget, a.samples, a.channels, a.sourceBits = winner, budget, int(scalar[0].count), len(scalar), int(scalar[0].sourceBits)
	a.ratio = float64(bestBytes) / float64(budget)
	interval := 64
	if winner == wire.AlgoNone {
		interval = 8
	} else if (secondBytes-bestBytes)*100 < secondBytes*2 {
		interval = 8
	} else if (secondBytes-bestBytes)*100 < secondBytes*5 {
		interval = 16
	}
	a.remaining = interval - 1
	return best, nil
}

func absHXA(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (a *hxaBundleAudit) encode(channels [][]int32, ids []uint16, rate float64, sourceBits int, scalar []hxaRecord) ([]hxaRecord, error) {
	var ch16 [][]int16
	if sourceBits == 16 {
		ch16 = make([][]int16, len(channels))
		for ch := range channels {
			ch16[ch] = make([]int16, len(channels[ch]))
			for i, v := range channels[ch] {
				ch16[ch][i] = int16(v)
			}
		}
	}
	return a.choose(scalar, func(algo wire.Algo) (hxaRecord, error) {
		var body []byte
		var err error
		if sourceBits == 16 {
			switch algo {
			case wire.AlgoMultiChannelRice:
				body, err = codec.EncodeMCRiceInt16(ch16, ids, rate)
			case wire.AlgoGraphRice:
				body, err = codec.EncodeGraphRiceInt16(ch16, ids, rate)
			case wire.AlgoMultiChannelFLAC:
				body, err = codec.EncodeMCFBInt16(ch16, ids, rate)
			}
		} else {
			switch algo {
			case wire.AlgoMultiChannelRice:
				body, err = codec.EncodeMCRiceInt24(channels, ids, rate)
			case wire.AlgoGraphRice:
				body, err = codec.EncodeGraphRiceInt24(channels, ids, rate)
			case wire.AlgoMultiChannelFLAC:
				body, err = codec.EncodeMCFBInt24(channels, ids, rate)
			}
		}
		if err != nil {
			return hxaRecord{}, err
		}
		descriptors := make([]byte, 0, len(channels)*codec.BundleChannelDescSize+len(body))
		for ch := range channels {
			descriptors = append(descriptors, codec.SerializeBundleChannelDesc(codec.BundleChannelDesc{ChannelIndex: uint16(ch)})...)
		}
		descriptors = append(descriptors, body...)
		return hxaRecord{kind: 3, algo: byte(algo), sourceBits: byte(sourceBits), model: uint32(len(channels)), count: uint32(len(channels[0])), body: descriptors}, nil
	})
}

func TestHXABundleAuditRespondsToLostBenefit(t *testing.T) {
	scalar := []hxaRecord{{sourceBits: 16, count: 160, body: make([]byte, 550)}, {sourceBits: 16, count: 160, body: make([]byte, 550)}}
	sizes := map[wire.Algo]int{wire.AlgoMultiChannelRice: 800, wire.AlgoGraphRice: 950, wire.AlgoMultiChannelFLAC: 1000}
	encode := func(algo wire.Algo) (hxaRecord, error) {
		return hxaRecord{kind: 3, algo: byte(algo), body: make([]byte, sizes[algo])}, nil
	}
	a := hxaBundleAudit{}
	first, err := a.choose(scalar, encode)
	if err != nil || wire.Algo(first[0].algo) != wire.AlgoMultiChannelRice {
		t.Fatal("initial audit", err)
	}
	if _, err := a.choose(scalar, encode); err != nil || a.audits != 1 || a.reuses != 1 {
		t.Fatal("stable reuse", err)
	}
	sizes[wire.AlgoMultiChannelRice] = 1200
	sizes[wire.AlgoGraphRice] = 700
	changed, err := a.choose(scalar, encode)
	if err != nil || wire.Algo(changed[0].algo) != wire.AlgoGraphRice || a.audits != 2 {
		t.Fatal("benefit drift did not audit", err)
	}
	// Cached attempt is reused within the full audit rather than encoded twice.
	if a.encodes != 7 {
		t.Fatalf("unexpected encoding attempts %d", a.encodes)
	}
	for i := 0; i < 70; i++ {
		if _, err := a.choose(scalar, encode); err != nil {
			t.Fatal(err)
		}
	}
	if a.audits < 3 {
		t.Fatal("no periodic audit")
	}
}

func TestHXABundleSkipForcesAudit(t *testing.T) {
	scalar := []hxaRecord{{sourceBits: 16, count: 160, body: make([]byte, 1000)}}
	mixed := []hxaRecord{{kind: 1, sourceBits: 16, count: 160, body: make([]byte, 400)}}
	a := hxaBundleAudit{algo: wire.AlgoGraphRice, remaining: 64, budget: hxaSize(scalar), samples: 160, channels: 1, sourceBits: 16, ratio: 0.9}
	for i := 0; i < 8; i++ {
		if !a.skipForReusedModel(scalar, mixed) {
			t.Fatal("expected skip")
		}
	}
	if a.remaining != 0 || a.skipForReusedModel(scalar, mixed) {
		t.Fatal("skip failed to force audit")
	}
	a.remaining = 64
	if a.skipForReusedModel(scalar, scalar) {
		t.Fatal("skipped without actual size advantage")
	}
}
