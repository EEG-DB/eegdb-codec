package bench_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// TestRealAlgorithmBenchmark compares real codec entry points on complete
// channels. It never cuts storage windows, forces an algorithm, or uses an
// exhaustive oracle. The encoder owns all internal partition decisions.
// Parsing, checksums and equality checks are outside codec timing. This is a
// codec payload benchmark, not an SSTable or database throughput benchmark.
func TestRealAlgorithmBenchmark(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no EDF recordings")
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			groups, err := loadRealEDFRateGroups(path, false)
			if err != nil {
				t.Fatal(err)
			}
			for _, group := range groups {
				if len(group.windows) != 0 {
					t.Fatal("complete-channel benchmark must not build storage windows")
				}
			}
			for _, mode := range []struct {
				name  string
				codec codec.BlockCodec
			}{{"balanced", codec.BlockCodecBalanced}, {"smallest", codec.BlockCodecSmallest}} {
				t.Run(mode.name, func(t *testing.T) {
					runtime.GC()
					var rawBytes, payloadBytes int64
					var encodeTime, decodeTime time.Duration
					algorithms := map[string]int{}
					channels := make([]map[string]any, 0)
					for _, group := range groups {
						for ch, id := range group.ids {
							var payload []byte
							var algo wire.Algo
							var count int
							if group.bits == 16 {
								values := group.channels16[ch]
								count = len(values)
								begin := time.Now()
								payload, algo, err = codec.EncodeInt16SamplesWithCodec(values, mode.codec, group.rate, wire.DefaultSegmentDurationSec)
								encodeTime += time.Since(begin)
								if err != nil {
									t.Fatalf("encode channel=%d: %v", id, err)
								}
								begin = time.Now()
								got, decodeErr := codec.DecodeInt16Samples(payload, algo, count)
								decodeTime += time.Since(begin)
								if decodeErr != nil || !slices.Equal(got, values) {
									t.Fatalf("INT16 complete-channel round trip channel=%d: %v", id, decodeErr)
								}
							} else {
								values := group.channels24[ch]
								count = len(values)
								begin := time.Now()
								payload, algo, err = codec.EncodeInt32SamplesWithCodec(values, mode.codec, group.rate, wire.DefaultSegmentDurationSec)
								encodeTime += time.Since(begin)
								if err != nil {
									t.Fatalf("encode channel=%d: %v", id, err)
								}
								begin = time.Now()
								got, decodeErr := codec.DecodeInt32Samples(payload, algo, count)
								decodeTime += time.Since(begin)
								if decodeErr != nil || !slices.Equal(got, values) {
									t.Fatalf("INT24 complete-channel round trip channel=%d: %v", id, decodeErr)
								}
							}
							rawBytes += int64(count * (group.bits / 8))
							payloadBytes += int64(len(payload))
							name := algo.String()
							algorithms[name]++
							channels = append(channels, map[string]any{"channel": id, "bits": group.bits, "sample_rate": group.rate, "samples": count, "algo": name, "algo_id": uint8(algo), "payload_B": len(payload), "payload_sha256": fmt.Sprintf("%x", sha256.Sum256(payload))})
						}
					}
					result := map[string]any{"file": filepath.Base(path), "mode": mode.name, "input_policy": "complete-channel", "raw_B": rawBytes, "payload_B": payloadBytes, "ratio": float64(rawBytes) / float64(payloadBytes), "encode_seconds": encodeTime.Seconds(), "decode_seconds": decodeTime.Seconds(), "encode_MBps": float64(rawBytes) / encodeTime.Seconds() / 1e6, "decode_MBps": float64(rawBytes) / decodeTime.Seconds() / 1e6, "round_trip": true, "algorithms": algorithms, "channels": channels}
					encoded, err := json.Marshal(result)
					if err != nil {
						t.Fatal(err)
					}
					fmt.Printf("ALGORITHM_RESULT %s\n", encoded)
				})
			}
		})
	}
}
