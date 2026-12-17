package bench_test

import (
	"fmt"
	"math"
	"os"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// BenchmarkCodec measures public, lossless scalar APIs. Parsing, fixture creation
// and equality checks are excluded. Every decode includes the normal API's parsing
// and validation costs; no prepared-reader cache is hidden in the measurements.
func BenchmarkCodec(b *testing.B) {
	for _, in := range inputs(b) {
		b.Run(in.name, func(b *testing.B) {
			for _, name := range []string{"lz4", "zstd", "flac", "wavpack", "fast", "balanced", "smallest", "shared-huffman"} {
				if in.width > 3 && (name == "flac" || name == "wavpack" || name == "shared-huffman") {
					continue
				}
				b.Run(name, func(b *testing.B) {
					if name == "shared-huffman" {
						n := 0
						switch v := in.values.(type) {
						case []int16:
							n = len(v)
						case []int32:
							n = len(v)
						}
						if n > 1<<20 || in.rate > 65536 || in.rate < 1 {
							b.Skip("input exceeds shared-Huffman payload/frame limits")
						}
					}
					mode := codec.BlockCodecSmallest
					if name != "shared-huffman" {
						var err error
						mode, err = codec.ParseBlockCodec(name)
						if err != nil {
							b.Fatal(err)
						}
					}
					opts := codec.SharedHuffmanOptions{FrameSamples: int(in.rate), SampleRate: in.rate, SegmentDurationSec: 1, BlockCodec: mode}
					switch values := in.values.(type) {
					case []int16:
						encode := func() ([]byte, wire.Algo, error) {
							if name == "shared-huffman" {
								return codec.EncodeInt16SharedHuffman(values, opts)
							}
							return codec.EncodeInt16SamplesWithCodec(values, mode, in.rate, 1)
						}
						runCodec(b, values, in.width, in.rate, encode, codec.DecodeInt16SamplesRange)
					case []int32:
						encode := func() ([]byte, wire.Algo, error) {
							if name == "shared-huffman" {
								return codec.EncodeInt24SharedHuffman(values, opts)
							}
							return codec.EncodeInt32SamplesWithCodec(values, mode, in.rate, 1)
						}
						runCodec(b, values, in.width, in.rate, encode, codec.DecodeInt32SamplesRange)
					case []float32:
						runCodec(b, values, in.width, in.rate, func() ([]byte, wire.Algo, error) {
							return codec.EncodeFloat32SamplesAuto(values, codec.FloatEncodingOptions{BlockCodec: mode, SampleRate: in.rate, SegmentDurationSec: 1})
						}, codec.DecodeFloat32SamplesRange)
					case []float64:
						runCodec(b, values, in.width, in.rate, func() ([]byte, wire.Algo, error) {
							return codec.EncodeFloat64SamplesAuto(values, codec.FloatEncodingOptions{BlockCodec: mode, SampleRate: in.rate, SegmentDurationSec: 1})
						}, codec.DecodeFloat64SamplesRange)
					}
				})
			}
		})
	}
}

func equalSamples[T comparable](tb testing.TB, got, want []T) {
	tb.Helper()
	if len(got) != len(want) {
		tb.Fatalf("sample count: got %d want %d", len(got), len(want))
	}
	for i, v := range want {
		equal := got[i] == v
		switch value := any(v).(type) {
		case float32:
			equal = math.Float32bits(any(got[i]).(float32)) == math.Float32bits(value)
		case float64:
			equal = math.Float64bits(any(got[i]).(float64)) == math.Float64bits(value)
		}
		if !equal {
			tb.Fatalf("sample %d differs", i)
		}
	}
}

func runCodec[T comparable](b *testing.B, values []T, width int, rate float64, encode func() ([]byte, wire.Algo, error), decode func([]byte, wire.Algo, int, int, int) ([]T, error)) {
	payload, algo, err := encode()
	if err != nil {
		b.Fatal(err)
	}
	verify := func(p []byte, a wire.Algo, start, end int) {
		got, e := decode(p, a, len(values), start, end)
		if e != nil {
			b.Fatal(e)
		}
		equalSamples(b, got, values[start:end])
	}
	verify(payload, algo, 0, len(values))
	count := min(len(values), max(1, int(math.Round(rate))))
	for _, start := range []int{0, (len(values) - count) / 2, len(values) - count} {
		verify(payload, algo, start, start+count)
	}
	report := func(b *testing.B) {
		b.ReportMetric(float64(len(payload)), "payload-B")
		b.ReportMetric(float64(len(values)*width), "raw-B")
		b.ReportMetric(float64(len(payload))/float64(len(values)*width), "payload/raw")
		b.ReportMetric(float64(len(payload)*8)/float64(len(values)), "bits/sample")
		b.ReportMetric(float64(algo), "algo-id")
	}
	b.Run("encode", func(b *testing.B) {
		var last []byte
		var a wire.Algo
		b.SetBytes(int64(len(values) * width))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			last, a, err = encode()
			if err != nil {
				b.Fatal(err)
			}
		}
		b.StopTimer()
		verify(last, a, 0, len(values))
		if len(last) != len(payload) || a != algo {
			b.Fatal("non-deterministic encoding")
		}
		report(b)
	})
	for _, operation := range []string{"decode-full", "decode-range-1s"} {
		b.Run(operation, func(b *testing.B) {
			size := len(values)
			if operation == "decode-range-1s" {
				size = count
			}
			var last []T
			start := 0
			b.SetBytes(int64(size * width))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start = (i * 997) % (len(values) - size + 1)
				last, err = decode(payload, algo, len(values), start, start+size)
				if err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			equalSamples(b, last, values[start:start+size])
			report(b)
			b.ReportMetric(float64(size), "samples/op")
		})
	}
}

// Bundles use four correlated channels and public multi-channel codecs. The
// logical sample axis concatenates channels; range reads target channel zero.
func BenchmarkCodecBundle(b *testing.B) {
	if os.Getenv("EEGDB_BENCH_INPUT") != "" {
		b.Skip("bundle fixture is synthetic; real channels use BenchmarkCodec")
	}
	// Real mixed-rate channels are measured independently by BenchmarkCodec.
	for _, name := range []string{"graph-rice", "mc-rice", "mc-flac"} {
		b.Run(name, func(b *testing.B) {
			const n = 8192
			values := make([][]int16, 4)
			ids := []uint16{0, 1, 2, 3}
			for ch := range values {
				values[ch] = make([]int16, n)
				for i := range values[ch] {
					values[ch][i] = int16(1000*math.Sin(float64(i)*0.12)) + int16(ch*3+i%7)
				}
			}
			encode := func() ([]byte, error) {
				switch name {
				case "graph-rice":
					return codec.EncodeGraphRiceInt16(values, ids, 512)
				case "mc-rice":
					return codec.EncodeMCRiceInt16(values, ids, 512)
				default:
					return codec.EncodeMCFBInt16(values, ids, 512)
				}
			}
			decode := func(p []byte, ch, start, end int) ([]int16, error) {
				switch name {
				case "graph-rice":
					return codec.DecodeGraphRiceInt16Channel(p, ch, start, end)
				case "mc-rice":
					return codec.DecodeMCRiceInt16Channel(p, ch, start, end)
				default:
					return codec.DecodeMCFBInt16Channel(p, ch, start, end)
				}
			}
			payload, err := encode()
			if err != nil {
				b.Fatal(err)
			}
			verify := func(p []byte) {
				for ch := range values {
					got, e := decode(p, ch, 0, n)
					if e != nil {
						b.Fatal(e)
					}
					equalSamples(b, got, values[ch])
				}
			}
			verify(payload)
			for _, op := range []string{"encode", "decode-full-all", "decode-range-1s-one"} {
				b.Run(op, func(b *testing.B) {
					raw := n * 4 * 2
					work := raw
					if op == "decode-range-1s-one" {
						work = 512 * 2
					}
					var last []byte
					var got []int16
					start := 0
					b.SetBytes(int64(work))
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						switch op {
						case "encode":
							last, err = encode()
						case "decode-full-all":
							for ch := range values {
								got, err = decode(payload, ch, 0, n)
								if err != nil {
									b.Fatal(err)
								}
							}
						default:
							start = (i * 997) % (n - 512 + 1)
							got, err = decode(payload, 0, start, start+512)
						}
						if err != nil {
							b.Fatal(err)
						}
					}
					b.StopTimer()
					if op == "encode" {
						verify(last)
					} else if op == "decode-full-all" {
						equalSamples(b, got, values[3])
					} else {
						equalSamples(b, got, values[0][start:start+512])
					}
					b.ReportMetric(float64(len(payload)), "payload-B")
					b.ReportMetric(float64(raw), "raw-B")
					b.ReportMetric(float64(len(payload))/float64(raw), "payload/raw")
				})
			}
		})
	}
}

func TestSyntheticLosslessRoundTrip(t *testing.T) {
	t.Setenv("EEGDB_BENCH_INPUT", "")
	for _, in := range inputs(t) {
		t.Run(in.name, func(t *testing.T) {
			switch v := in.values.(type) {
			case []int16:
				p, a, e := codec.EncodeInt16Samples(v)
				if e != nil {
					t.Fatal(e)
				}
				got, e := codec.DecodeInt16Samples(p, a, len(v))
				if e != nil {
					t.Fatal(e)
				}
				equalSamples(t, got, v)
			case []int32:
				p, a, e := codec.EncodeInt32Samples(v)
				if e != nil {
					t.Fatal(e)
				}
				got, e := codec.DecodeInt32Samples(p, a, len(v))
				if e != nil {
					t.Fatal(e)
				}
				equalSamples(t, got, v)
			case []float32:
				p, a, e := codec.EncodeFloat32Samples(v)
				if e != nil {
					t.Fatal(e)
				}
				got, e := codec.DecodeFloat32Samples(p, a, len(v))
				if e != nil {
					t.Fatal(e)
				}
				equalSamples(t, got, v)
			case []float64:
				p, a, e := codec.EncodeFloat64Samples(v)
				if e != nil {
					t.Fatal(e)
				}
				got, e := codec.DecodeFloat64Samples(p, a, len(v))
				if e != nil {
					t.Fatal(e)
				}
				equalSamples(t, got, v)
			default:
				t.Fatal(fmt.Sprintf("unsupported %T", v))
			}
		})
	}
}

// A fresh selector encodes a complete sequence per iteration. Its cached choices
// are reused across one-second chunks inside that sequence, not across b.N.
func BenchmarkCodecStream(b *testing.B) {
	for _, in := range inputs(b) {
		if in.width > 3 {
			continue
		}
		b.Run(in.name, func(b *testing.B) {
			for _, mode := range []codec.BlockCodec{codec.BlockCodecFast, codec.BlockCodecBalanced, codec.BlockCodecSmallest} {
				b.Run(mode.String(), func(b *testing.B) {
					run := func(verify bool) (int, int, int, error) {
						selector := codec.NewAdaptiveSelector(1, mode)
						bytes, reused, chunks := 0, 0, 0
						step := max(1, int(math.Round(in.rate)))
						var n int
						switch v := in.values.(type) {
						case []int16:
							n = len(v)
						case []int32:
							n = len(v)
						}
						for start := 0; start < n; start += step {
							end := min(start+step, n)
							var enc codec.AdaptiveEncoding
							var err error
							switch v := in.values.(type) {
							case []int16:
								enc, err = selector.EncodeInt16(0, v[start:end], in.rate)
							case []int32:
								enc, err = selector.EncodeInt24(0, v[start:end], in.rate)
							}
							if err != nil {
								return 0, 0, 0, err
							}
							bytes += len(enc.Payload)
							chunks++
							if enc.Reused {
								reused++
							}
							if verify {
								switch v := in.values.(type) {
								case []int16:
									got, e := codec.DecodeInt16Samples(enc.Payload, enc.Algo, end-start)
									if e != nil {
										return 0, 0, 0, e
									}
									equalSamples(b, got, v[start:end])
								case []int32:
									got, e := codec.DecodeInt32Samples(enc.Payload, enc.Algo, end-start)
									if e != nil {
										return 0, 0, 0, e
									}
									equalSamples(b, got, v[start:end])
								}
							}
						}
						return bytes, reused, chunks, nil
					}
					expected, reused, chunks, err := run(true)
					if err != nil {
						b.Fatal(err)
					}
					n := 0
					switch v := in.values.(type) {
					case []int16:
						n = len(v)
					case []int32:
						n = len(v)
					}
					b.SetBytes(int64(n * in.width))
					b.ReportAllocs()
					b.ResetTimer()
					last := 0
					for i := 0; i < b.N; i++ {
						last, _, _, err = run(false)
						if err != nil {
							b.Fatal(err)
						}
					}
					b.StopTimer()
					if last != expected {
						b.Fatal("non-deterministic stream encoding")
					}
					b.ReportMetric(float64(expected), "payload-B")
					b.ReportMetric(float64(n*in.width), "raw-B")
					b.ReportMetric(float64(expected)/float64(n*in.width), "payload/raw")
					b.ReportMetric(float64(reused), "reused-chunks")
					b.ReportMetric(float64(chunks), "chunks/op")
				})
			}
		})
	}
}
