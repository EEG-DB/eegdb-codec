package bench_test

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// TestRealEDFSharedHuffmanLayoutAudit separates the cost of SHF1's random
// access frames from the cost of repeating a self-contained model for every
// storage group. It is an offline diagnostic and is excluded without real EDF
// data, like the other tests in this package.
func TestRealEDFSharedHuffmanLayoutAudit(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	channels, bits, rate, err := readDigitalEDF(filepath.Join(dir, "S001_merged.edf"))
	if err != nil {
		t.Fatal(err)
	}
	if bits != 16 {
		t.Fatalf("S001 source bits=%d, want 16", bits)
	}
	type totals struct {
		payload, models, directories, warmups int64
		selected, fallback                    int
	}
	encode := func(groupSeconds, frameSeconds int) totals {
		var total totals
		groupSamples := max(1, int(math.Round(rate*float64(groupSeconds))))
		frameSamples := max(1, int(math.Round(rate*float64(frameSeconds))))
		options := codec.SharedHuffmanOptions{FrameSamples: frameSamples, SampleRate: rate, SegmentDurationSec: float64(frameSeconds), BlockCodec: codec.BlockCodecSmallest}
		for _, channel := range channels {
			for start := 0; start < len(channel); start += groupSamples {
				values := channel[start:min(start+groupSamples, len(channel))]
				v := make([]int16, len(values))
				for i, x := range values {
					v[i] = int16(x)
				}
				payload, algo, e := codec.EncodeInt16SharedHuffman(v, options)
				if e != nil {
					t.Fatal(e)
				}
				total.payload += int64(len(payload))
				if algo != wire.AlgoSharedHuffman {
					total.fallback++
					continue
				}
				total.selected++
				modelBytes := int64(binary.LittleEndian.Uint32(payload[20:24]))
				frameCount := int64(binary.LittleEndian.Uint32(payload[16:20]))
				total.models += modelBytes
				total.directories += frameCount * 16
				total.warmups += frameCount * 4
			}
		}
		return total
	}
	samples := int64(len(channels) * len(channels[0]))
	for _, groupSeconds := range []int{64, 1615} {
		for _, frameSeconds := range []int{1, 2, 4, 8, 16, 32, 64} {
			if frameSeconds > groupSeconds {
				continue
			}
			r := encode(groupSeconds, frameSeconds)
			t.Logf("group=%ds frame=%ds payload=%d B bps=%.4f models=%d B directories=%d B warmups=%d B selected=%d fallback=%d", groupSeconds, frameSeconds, r.payload, 8*float64(r.payload)/float64(samples), r.models, r.directories, r.warmups, r.selected, r.fallback)
		}
	}
}

func TestRealEDFSharedHuffmanReferencedAudit(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	channels, bits, rate, err := readDigitalEDF(filepath.Join(dir, "S001_merged.edf"))
	if err != nil || bits != 16 {
		t.Fatal(err, bits)
	}
	frame := int(math.Round(rate * 4))
	group := int(math.Round(rate * 64))
	options := codec.SharedHuffmanOptions{FrameSamples: frame, SampleRate: rate, SegmentDurationSec: 4, BlockCodec: codec.BlockCodecSmallest}
	var referenced, selfContained, baseline, models int64
	for _, channel := range channels {
		v := make([]int16, len(channel))
		for i, value := range channel {
			v[i] = int16(value)
		}
		model, e := codec.TrainInt16SharedHuffmanModel(v, 32768)
		if e != nil {
			t.Fatal(e)
		}
		modelData, _ := model.MarshalBinary()
		models += int64(len(modelData) + 12)
		for start := 0; start < len(v); start += group {
			part := v[start:min(start+group, len(v))]
			ordinary, _, e := codec.EncodeInt16SamplesWithCodec(part, codec.BlockCodecSmallest, rate, 4)
			if e != nil {
				t.Fatal(e)
			}
			self, _, e := codec.EncodeInt16SharedHuffman(part, options)
			if e != nil {
				t.Fatal(e)
			}
			ref, e := codec.EncodeInt16SharedHuffmanReferenced(part, options, model, 1)
			if e != nil {
				t.Fatal(e)
			}
			baseline += int64(len(ordinary))
			selfContained += int64(len(self))
			referenced += int64(min(len(ref), len(ordinary)))
		}
	}
	t.Logf("ordinary=%d B self-contained=%d B referenced+models=%d B model-dictionary=%d B", baseline, selfContained, referenced+models, models)
}

func TestRealEDFSharedHuffmanProduction(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no EDF files", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			channels, bits, rate, err := readDigitalEDF(path)
			if err != nil {
				t.Fatal(err)
			}
			frame := max(1, int(math.Round(rate)))
			options := codec.SharedHuffmanOptions{FrameSamples: frame, SampleRate: rate, SegmentDurationSec: 1, BlockCodec: codec.BlockCodecSmallest}
			var baselineBytes, selectedBytes int64
			selected, fallback := 0, 0
			for _, channel := range channels {
				for start := 0; start < len(channel); start += 64 * frame {
					values := channel[start:min(start+64*frame, len(channel))]
					var payload, baseline []byte
					var algo wire.Algo
					if bits == 16 {
						v := make([]int16, len(values))
						for i, x := range values {
							v[i] = int16(x)
						}
						baseline, _, err = codec.EncodeInt16SamplesWithCodec(v, options.BlockCodec, rate, 1)
						if err != nil {
							t.Fatal(err)
						}
						payload, algo, err = codec.EncodeInt16SharedHuffman(v, options)
						if err != nil {
							t.Fatal(err)
						}
						got, e := codec.DecodeInt16Samples(payload, algo, len(v))
						if e != nil || !equalInt16(v, got) {
							t.Fatal("production INT16 round trip", e)
						}
					} else {
						baseline, _, err = codec.EncodeInt32SamplesWithCodec(values, options.BlockCodec, rate, 1)
						if err != nil {
							t.Fatal(err)
						}
						payload, algo, err = codec.EncodeInt24SharedHuffman(values, options)
						if err != nil {
							t.Fatal(err)
						}
						got, e := codec.DecodeInt32Samples(payload, algo, len(values))
						if e != nil || !equalInt32(values, got) {
							t.Fatal("production INT24 round trip", e)
						}
					}
					if len(payload) > len(baseline) {
						t.Fatal("complete payload exceeds ordinary baseline")
					}
					baselineBytes += int64(len(baseline))
					selectedBytes += int64(len(payload))
					if algo == wire.AlgoSharedHuffman {
						selected++
						dt := wire.DataTypeADC_RAW_INT16
						if bits == 24 {
							dt = wire.DataTypeADC_RAW_INT24
						}
						reader, e := codec.NewSharedHuffmanReader(payload, dt, len(values))
						if e != nil {
							t.Fatal(e)
						}
						for _, span := range [][2]int{{max(0, len(values)-frame), len(values)}, {max(0, frame-1), min(len(values), frame+3)}} {
							got, e := reader.ReadRange(span[0], span[1])
							if e != nil || !equalInt32(values[span[0]:span[1]], got) {
								t.Fatal("production random range", e)
							}
						}
					} else {
						fallback++
					}
				}
			}
			n := float64(len(channels) * len(channels[0]))
			t.Logf("ordinary grouped baseline=%d B SHF1-selected=%d B bps=%.4f saving=%.2f%% selected=%d fallback=%d", baselineBytes, selectedBytes, 8*float64(selectedBytes)/n, 100*(1-float64(selectedBytes)/float64(baselineBytes)), selected, fallback)
		})
	}
}

// The first channel's first 64 seconds per file form a repeatable fixture.
// I/O is outside timing. Encode includes ordinary baseline comparison; range
// reads compare parse+CRC versus an owned, validated reader constructed once.
func BenchmarkSharedHuffmanProduction(b *testing.B) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		b.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		b.Fatal("no EDF files", err)
	}
	for _, path := range paths {
		b.Run(filepath.Base(path), func(b *testing.B) {
			channels, bits, rate, err := readDigitalEDF(path)
			if err != nil {
				b.Fatal(err)
			}
			frame := max(1, int(math.Round(rate)))
			samples := channels[0][:min(len(channels[0]), 64*frame)]
			v := make([]int16, len(samples))
			for i, x := range samples {
				v[i] = int16(x)
			}
			options := codec.SharedHuffmanOptions{FrameSamples: frame, SampleRate: rate, SegmentDurationSec: 1, BlockCodec: codec.BlockCodecSmallest}
			encode := func() ([]byte, wire.Algo, error) {
				if bits == 16 {
					return codec.EncodeInt16SharedHuffman(v, options)
				}
				return codec.EncodeInt24SharedHuffman(samples, options)
			}
			payload, algo, err := encode()
			if err != nil {
				b.Fatal(err)
			}
			start, end := min(frame-1, len(samples)), min(frame+159, len(samples))
			b.Run("encode", func(b *testing.B) {
				b.SetBytes(int64(len(samples) * bits / 8))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, _, err := encode(); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(len(payload)), "payload-B")
			})
			b.Run("range-cold", func(b *testing.B) {
				b.SetBytes(int64((end - start) * bits / 8))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if bits == 16 {
						_, err = codec.DecodeInt16SamplesRange(payload, algo, len(samples), start, end)
					} else {
						_, err = codec.DecodeInt32SamplesRange(payload, algo, len(samples), start, end)
					}
					if err != nil {
						b.Fatal(err)
					}
				}
			})
			if algo == wire.AlgoSharedHuffman {
				dt := wire.DataTypeADC_RAW_INT16
				if bits == 24 {
					dt = wire.DataTypeADC_RAW_INT24
				}
				reader, err := codec.NewSharedHuffmanReader(payload, dt, len(samples))
				if err != nil {
					b.Fatal(err)
				}
				b.Run("range-prepared", func(b *testing.B) {
					b.SetBytes(int64((end - start) * bits / 8))
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						if _, err := reader.ReadRange(start, end); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}
