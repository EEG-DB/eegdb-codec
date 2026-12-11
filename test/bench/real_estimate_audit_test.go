package bench_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// TestRealEstimateAudit measures the selector's exported decision estimate
// against the actual payload for complete, independent storage-sized chunks.
// The estimate is only comparable when the planned and final codec agree.
// This is not an exhaustive best-algorithm oracle.
func TestRealEstimateAudit(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	seconds := 30
	if value := os.Getenv("EEGDB_BENCH_WINDOW_SECONDS"); value != "" {
		var err error
		seconds, err = strconv.Atoi(value)
		if err != nil || seconds < 1 {
			t.Fatal("invalid EEGDB_BENCH_WINDOW_SECONDS")
		}
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no EDF recordings")
	}
	for _, path := range paths {
		groups, err := loadRealEDFRateGroups(path, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []struct {
			name  string
			codec codec.BlockCodec
		}{{"balanced", codec.BlockCodecBalanced}, {"smallest", codec.BlockCodecSmallest}} {
			selector := codec.NewAdaptiveSelector(wire.DefaultSegmentDurationSec, mode.codec)
			var chunks, explored, reused, fallback, estimated, rawBytes, payloadBytes int64
			var encodeTime time.Duration
			errors := make([]float64, 0)
			algoCounts := map[string]int{}
			for _, group := range groups {
				window := max(1, int(math.Round(float64(seconds)*group.rate)))
				for ch, id := range group.ids {
					total := 0
					if group.bits == 16 {
						total = len(group.channels16[ch])
					} else {
						total = len(group.channels24[ch])
					}
					for start := 0; start < total; start += window {
						end := min(total, start+window)
						begin := time.Now()
						var result codec.AdaptiveEncoding
						if group.bits == 16 {
							result, err = selector.EncodeInt16(uint64(id), group.channels16[ch][start:end], group.rate)
						} else {
							result, err = selector.EncodeInt24(uint64(id), group.channels24[ch][start:end], group.rate)
						}
						encodeTime += time.Since(begin)
						if err != nil {
							t.Fatal(err)
						}
						if group.bits == 16 {
							decoded, decodeErr := codec.DecodeInt16Samples(result.Payload, result.Algo, end-start)
							if decodeErr != nil || !slices.Equal(decoded, group.channels16[ch][start:end]) {
								t.Fatalf("INT16 mismatch channel=%d start=%d: %v", id, start, decodeErr)
							}
						} else {
							decoded, decodeErr := codec.DecodeInt32Samples(result.Payload, result.Algo, end-start)
							if decodeErr != nil || !slices.Equal(decoded, group.channels24[ch][start:end]) {
								t.Fatalf("INT24 mismatch channel=%d start=%d: %v", id, start, decodeErr)
							}
						}
						chunks++
						rawBytes += int64((end - start) * group.bits / 8)
						payloadBytes += int64(len(result.Payload))
						algoCounts[result.Algo.String()]++
						if result.Explored {
							explored++
						}
						if result.Reused {
							reused++
						}
						if result.Explored && result.PlannedAlgo != result.Algo {
							fallback++
						}
						if result.Explored && result.PlannedAlgo == result.Algo && result.EstimatedBytes > 0 && len(result.Payload) > 0 {
							estimated++
							errors = append(errors, math.Abs(float64(result.EstimatedBytes-len(result.Payload)))/float64(len(result.Payload)))
						}
					}
				}
			}
			slices.Sort(errors)
			p50, p95 := 0.0, 0.0
			if len(errors) > 0 {
				p50 = errors[len(errors)/2]
				p95 = errors[(len(errors)*95+99)/100-1]
			}
			report := map[string]any{"file": filepath.Base(path), "mode": mode.name,
				"window_seconds": seconds, "chunks": chunks, "explored": explored,
				"reused": reused, "fallback": fallback, "estimated_comparable": estimated,
				"estimate_abs_relative_error_p50": p50, "estimate_abs_relative_error_p95": p95,
				"raw_B": rawBytes, "payload_B": payloadBytes,
				"encode_seconds": encodeTime.Seconds(), "round_trip": true,
				"algorithms": algoCounts}
			encoded, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Printf("ESTIMATE_RESULT %s\n", encoded)
		}
	}
}
