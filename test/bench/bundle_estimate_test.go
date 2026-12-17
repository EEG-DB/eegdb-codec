package bench_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/strategy"
	"github.com/EEG-DB/eegdb-codec/pkg/codec"
)

// BenchmarkBundleEstimate audits aligned digital cohorts from the middle
// of a recording. Only estimator calls on existing scalar profiles are timed.
func BenchmarkBundleEstimate(b *testing.B) {
	data := inputs(b)
	auditCohorts(b, data, codec.EncodeMCRiceInt16, codec.DecodeMCRiceInt16Channel, codec.EncodeGraphRiceInt16, codec.DecodeGraphRiceInt16Channel)
	auditCohorts(b, data, codec.EncodeMCRiceInt24, codec.DecodeMCRiceInt24Channel, codec.EncodeGraphRiceInt24, codec.DecodeGraphRiceInt24Channel)
}

func auditCohorts[T int16 | int32](b *testing.B, data []input, mc func([][]T, []uint16, float64) ([]byte, error), unmc func([]byte, int, int, int) ([]T, error), graph func([][]T, []uint16, float64) ([]byte, error), ungraph func([]byte, int, int, int) ([]T, error)) {
	type key struct {
		rate  float64
		count int
	}
	groups := map[key][][]T{}
	var keys []key
	for _, in := range data {
		if v, ok := in.values.([]T); ok {
			k := key{in.rate, len(v)}
			if len(groups[k]) == 0 {
				keys = append(keys, k)
			}
			groups[k] = append(groups[k], v)
		}
	}
	for _, k := range keys {
		group := groups[k]
		if len(group) < 2 {
			continue
		}
		for _, seconds := range []int{1, 10, 30} {
			n := int(math.Round(k.rate * float64(seconds)))
			if n < 1 || n > k.count {
				continue
			}
			b.Run(fmt.Sprintf("%T/%gHz/%dch/%ds", group[0][0], k.rate, len(group), seconds), func(b *testing.B) {
				x := make([][]T, len(group))
				profiles := make([]strategy.SignalProfile, len(x))
				ids := make([]uint16, len(x))
				s := strategy.NewAdaptiveSelector(1, block.BlockCodecBalanced)
				separate := 0
				for i, v := range group {
					start := (k.count - n) / 2
					x[i] = v[start : start+n]
					ids[i] = uint16(i)
					var a strategy.AdaptiveEncoding
					var err error
					switch y := any(x[i]).(type) {
					case []int16:
						a, err = s.EncodeInt16(uint64(i), y, k.rate)
					case []int32:
						a, err = s.EncodeInt32(uint64(i), y, k.rate)
					}
					if err != nil {
						b.Fatal(err)
					}
					profiles[i] = a.Profile
					separate += len(a.Payload)
				}
				measure := func(enc func([][]T, []uint16, float64) ([]byte, error), dec func([]byte, int, int, int) ([]T, error)) int {
					payload, err := enc(x, ids, k.rate)
					if err != nil {
						b.Fatal(err)
					}
					for i, v := range x {
						got, err := dec(payload, i, 0, n)
						if err != nil {
							b.Fatal(err)
						}
						equalSamples(b, got, v)
					}
					return len(payload) + len(x)*codec.BundleChannelDescSize
				}
				actualMC, actualGraph := measure(mc, unmc), measure(graph, ungraph)
				var ref, g int
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					ref, g = strategy.AuditBundleCosts(x, profiles, k.rate)
				}
				b.StopTimer()
				b.ReportMetric(float64(ref), "mc-est-B")
				b.ReportMetric(float64(g), "graph-est-B")
				b.ReportMetric(float64(actualMC), "mc-B")
				b.ReportMetric(float64(actualGraph), "graph-B")
				b.ReportMetric(float64(separate), "separate-B")
			})
		}
	}
}

func BenchmarkScalarEstimate(b *testing.B) {
	for _, in := range inputs(b) {
		switch v := in.values.(type) {
		case []int16:
			benchScalar(b, in, v)
		case []int32:
			benchScalar(b, in, v)
		}
	}
}

func benchScalar[T int16 | int32](b *testing.B, in input, v []T) {
	b.Run(in.name, func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			codec.EstimateBalancedPCM(v, in.rate, 1)
		}
	})
}
