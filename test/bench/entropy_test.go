package bench_test

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// TestRealEDFEntropy is an offline diagnostic, excluded unless real data is set.
// Histograms are pooled over time separately for each channel, never mixing
// channel offsets. These marginal entropies are references, not entropy rates
// or lower bounds on codecs exploiting temporal/cross-channel context.
func TestRealEDFEntropy(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no EDF recordings", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			channels, bits, rate, err := readDigitalEDF(path)
			if err != nil {
				t.Fatal(err)
			}
			var entropy [3]float64
			for _, samples := range channels {
				var hist [3]map[int64]uint64
				for order := range hist {
					hist[order] = make(map[int64]uint64)
				}
				for i, sample := range samples {
					hist[0][int64(sample)]++
					if i >= 1 {
						hist[1][int64(sample)-int64(samples[i-1])]++
					}
					if i >= 2 {
						hist[2][int64(sample)-2*int64(samples[i-1])+int64(samples[i-2])]++
					}
				}
				for order, counts := range hist {
					entropy[order] += histogramEntropy(counts)
				}
			}
			for order := range entropy {
				entropy[order] /= float64(len(channels))
			}
			t.Logf("bits=%d channels=%d rate=%.0f samples/channel=%d H(raw)=%.4f H(delta)=%.4f H(delta2)=%.4f bit/sample (per-channel pooled plug-in estimates)", bits, len(channels), rate, len(channels[0]), entropy[0], entropy[1], entropy[2])
			ids := make([]uint16, len(channels))
			for ch := range ids {
				ids[ch] = uint16(ch)
			}
			for _, mode := range []codec.BlockCodec{codec.BlockCodecFast, codec.BlockCodecBalanced, codec.BlockCodecSmallest} {
				selector := codec.NewAdaptiveSelector(wire.DefaultSegmentDurationSec, mode)
				var scalarTotal, finalTotal int64
				step := max(1, int(math.Round(rate)))
				for start := 0; start < len(channels[0]); start += step {
					end := min(start+step, len(channels[0]))
					chunk24 := sliceInt24Channels(channels, start, end)
					chunk16 := make([][]int16, len(channels))
					profiles := make([]codec.AdaptiveProfile, len(channels))
					separate := 0
					for ch := range channels {
						var result codec.AdaptiveEncoding
						if bits == 16 {
							chunk16[ch] = make([]int16, end-start)
							for i, v := range chunk24[ch] {
								chunk16[ch][i] = int16(v)
							}
							result, err = selector.EncodeInt16(uint64(ch), chunk16[ch], rate)
						} else {
							result, err = selector.EncodeInt24(uint64(ch), chunk24[ch], rate)
						}
						if err != nil {
							t.Fatal(err)
						}
						profiles[ch] = result.Profile
						separate += len(result.Payload)
					}
					var bundle codec.BundleEncoding
					var decided bool
					if bits == 16 {
						bundle, decided, err = selector.TryCachedBundleInt16WithProfiles(ids, chunk16, profiles, rate, separate)
						if err == nil && !decided {
							bundle, err = selector.ExploreBundleInt16WithProfiles(ids, chunk16, profiles, rate, separate)
						}
					} else {
						bundle, decided, err = selector.TryCachedBundleInt24WithProfiles(ids, chunk24, profiles, rate, separate)
						if err == nil && !decided {
							bundle, err = selector.ExploreBundleInt24WithProfiles(ids, chunk24, profiles, rate, separate)
						}
					}
					if err != nil {
						t.Fatal(err)
					}
					scalarTotal += int64(separate)
					if bundle.Used {
						finalTotal += int64(len(bundle.Payload) + len(channels)*codec.BundleChannelDescSize)
					} else {
						finalTotal += int64(separate)
					}
				}
				n := float64(len(channels) * len(channels[0]))
				t.Logf("mode=%s scalar=%.4f final=%.4f bit/sample ratio=%.4fx payload=%d B (excludes storage headers)", mode, float64(scalarTotal)*8/n, float64(finalTotal)*8/n, float64(bits)*n/(8*float64(finalTotal)), finalTotal)
			}
		})
	}
}

func histogramEntropy(counts map[int64]uint64) float64 {
	var total uint64
	for _, count := range counts {
		total += count
	}
	var entropy float64
	for _, count := range counts {
		p := float64(count) / float64(total)
		entropy -= p * math.Log2(p)
	}
	return entropy
}
