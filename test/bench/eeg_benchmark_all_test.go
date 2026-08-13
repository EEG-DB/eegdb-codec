package bench_test

import (
	"github.com/eegdb/eegdb-codec/pkg/codec"
	"math"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/format/flac"
	"github.com/eegdb/eegdb-codec/internal/codec/segment"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/framebp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/gorilla"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

type int16BenchmarkCodec struct {
	name   string
	encode func([]int16) ([]byte, uint8, error)
	decode func([]byte, uint8, int, int, int) ([]int16, error)
}

func benchmarkAdditionalEEGCodecs(b *testing.B, channels [][]int16, ids []uint16, rate float64, window int) {
	segmentSize := segment.SamplesForRate(rate)
	int16Codecs := []int16BenchmarkCodec{
		{
			name: "delta-bitpack",
			encode: func(samples []int16) ([]byte, uint8, error) {
				p, err := deltabp.EncodeSegmentedInt16(samples, segmentSize)
				return p, uint8(wire.AlgoDeltaBitPack), err
			},
			decode: codec.DecodeInt16SamplesRange,
		},
		{
			name: "predictive-bitpack",
			encode: func(samples []int16) ([]byte, uint8, error) {
				p, err := deltabp.EncodePredictiveSegmentedInt16(samples, segmentSize)
				return p, uint8(wire.AlgoDeltaBitPack), err
			},
			decode: codec.DecodeInt16SamplesRange,
		},
		{
			name: "predictive-zstd",
			encode: func(samples []int16) ([]byte, uint8, error) {
				inner, err := deltabp.EncodePredictiveSegmentedInt16(samples, segmentSize)
				if err != nil {
					return nil, 0, err
				}
				p, algo, err := block.Wrap(inner, wire.AlgoDeltaBitPack, block.BlockCodecZstd)
				return p, uint8(algo), err
			},
			decode: codec.DecodeInt16SamplesRange,
		},
	}
	for _, cfg := range []struct {
		name  string
		codec codec.BlockCodec
	}{
		{"delta-lz4", codec.BlockCodecLZ4},
		{"delta-zstd", codec.BlockCodecZstd},
		{"flac", codec.BlockCodecFLAC},
		{"wavpack", codec.BlockCodecWavPack},
		{"best", codec.BlockCodecBest},
	} {
		cfg := cfg
		int16Codecs = append(int16Codecs, int16BenchmarkCodec{
			name: cfg.name,
			encode: func(samples []int16) ([]byte, uint8, error) {
				return codec.EncodeInt16SamplesWithCodec(samples, cfg.codec, rate)
			},
			decode: codec.DecodeInt16SamplesRange,
		})
	}
	for _, c := range int16Codecs {
		benchmarkInt16PerChannelCodec(b, c, channels, window)
	}

	benchmarkBundleCodec(b, "multi-channel-rice", channels, ids, rate, window,
		codec.EncodeMCRiceInt16, codec.DecodeMCRiceInt16Channel)
	benchmarkBundleCodec(b, "graph-zstd", channels, ids, rate, window,
		codec.EncodeGraphZstdInt16, codec.DecodeGraphZstdInt16Channel)

	// FLAC supports at most eight channels per stream. Use the first group and
	// account only for those channels in its size and throughput metrics.
	flacChannels := len(channels)
	if flacChannels > flac.MaxMultiChannelFLAC {
		flacChannels = flac.MaxMultiChannelFLAC
	}
	if flacChannels >= 2 {
		benchmarkBundleCodec(b, "multi-channel-flac", channels[:flacChannels], ids[:flacChannels], rate, window,
			flac.EncodeMCFBInt16, flac.DecodeMCFBInt16Channel)
	}

	benchmarkLossyInt16Codec(b, "dwt-lossy", channels, rate, window, codec.LossyCodecDWT)
	benchmarkLossyInt16Codec(b, "dct-lossy", channels, rate, window, codec.LossyCodecDCT)
	benchmarkFloat32Codecs(b, channels, rate, window)
	benchmarkFrameBitPackInt24(b, channels, window)
}

func benchmarkInt16PerChannelCodec(b *testing.B, c int16BenchmarkCodec, channels [][]int16, window int) {
	b.Run("int16-lossless/"+c.name, func(b *testing.B) {
		payloads := make([][]byte, len(channels))
		algos := make([]uint8, len(channels))
		compressed := 0
		for ch := range channels {
			var err error
			payloads[ch], algos[ch], err = c.encode(channels[ch])
			if err != nil {
				b.Fatal(err)
			}
			compressed += len(payloads[ch])
			decoded, decodeErr := c.decode(payloads[ch], algos[ch], len(channels[ch]), 0, len(channels[ch]))
			if decodeErr != nil {
				b.Fatal(decodeErr)
			}
			assertInt16Equal(b, channels[ch], decoded)
		}
		rawBytes := len(channels) * len(channels[0]) * 2
		last := len(channels) - 1

		b.Run("encode", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, samples := range channels {
					p, _, err := c.encode(samples)
					if err != nil {
						b.Fatal(err)
					}
					benchmarkPayloadSink = p
				}
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, compressed)
		})
		b.Run("decode-full-all-channels", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for ch := range channels {
					v, err := c.decode(payloads[ch], algos[ch], len(channels[ch]), 0, len(channels[ch]))
					if err != nil {
						b.Fatal(err)
					}
					benchmarkSamplesSink = v
				}
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, compressed)
		})
		b.Run("decode-range-1s-one-channel", func(b *testing.B) {
			span := len(channels[last]) - window + 1
			b.SetBytes(int64(window * 2))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start := (i * 997) % span
				v, err := c.decode(payloads[last], algos[last], len(channels[last]), start, start+window)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkSamplesSink = v
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, compressed)
			b.ReportMetric(float64(window), "samples/read")
		})
	})
}

type bundleEncode func([][]int16, []uint16, float64) ([]byte, error)
type bundleDecode func([]byte, int, int, int) ([]int16, error)

func benchmarkBundleCodec(b *testing.B, name string, channels [][]int16, ids []uint16, rate float64, window int, encode bundleEncode, decode bundleDecode) {
	b.Run("int16-multichannel-lossless/"+name, func(b *testing.B) {
		payload, err := encode(channels, ids, rate)
		if err != nil {
			b.Fatal(err)
		}
		rawBytes := len(channels) * len(channels[0]) * 2
		last := len(channels) - 1
		for ch := range channels {
			decoded, e := decode(payload, ch, 0, len(channels[ch]))
			if e != nil {
				b.Fatal(e)
			}
			assertInt16Equal(b, channels[ch], decoded)
		}
		b.Run("encode", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				p, err := encode(channels, ids, rate)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkPayloadSink = p
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, len(payload))
		})
		b.Run("decode-full-all-channels", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for ch := range channels {
					v, err := decode(payload, ch, 0, len(channels[ch]))
					if err != nil {
						b.Fatal(err)
					}
					benchmarkSamplesSink = v
				}
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, len(payload))
		})
		b.Run("decode-range-1s-one-channel", func(b *testing.B) {
			span := len(channels[last]) - window + 1
			b.SetBytes(int64(window * 2))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start := (i * 997) % span
				v, err := decode(payload, last, start, start+window)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkSamplesSink = v
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, len(payload))
			b.ReportMetric(float64(window), "samples/read")
		})
	})
}

func benchmarkLossyInt16Codec(b *testing.B, name string, channels [][]int16, rate float64, window int, lossy codec.LossyCodec) {
	b.Run("int16-lossy/"+name, func(b *testing.B) {
		params := codec.DefaultLossyParams()
		payloads := make([][]byte, len(channels))
		algos := make([]uint8, len(channels))
		compressed := 0
		for ch := range channels {
			var err error
			payloads[ch], algos[ch], err = codec.EncodeLossyInt16(channels[ch], lossy, rate, params)
			if err != nil {
				b.Fatal(err)
			}
			compressed += len(payloads[ch])
		}
		rawBytes := len(channels) * len(channels[0]) * 2
		last := len(channels) - 1
		b.Run("encode", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, samples := range channels {
					p, _, err := codec.EncodeLossyInt16(samples, lossy, rate, params)
					if err != nil {
						b.Fatal(err)
					}
					benchmarkPayloadSink = p
				}
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, compressed)
		})
		b.Run("decode-full-all-channels", func(b *testing.B) {
			decoded := make([][]int16, len(channels))
			for ch := range channels {
				var err error
				decoded[ch], err = codec.DecodeLossyInt16Range(payloads[ch], algos[ch], len(channels[ch]), 0, len(channels[ch]))
				if err != nil {
					b.Fatal(err)
				}
			}
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for ch := range channels {
					v, err := codec.DecodeLossyInt16Range(payloads[ch], algos[ch], len(channels[ch]), 0, len(channels[ch]))
					if err != nil {
						b.Fatal(err)
					}
					benchmarkSamplesSink = v
				}
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, compressed)
			reportInt16LossyQuality(b, channels, decoded)
		})
		b.Run("decode-range-1s-one-channel-full-scan", func(b *testing.B) {
			span := len(channels[last]) - window + 1
			b.SetBytes(int64(window * 2))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start := (i * 997) % span
				v, err := codec.DecodeLossyInt16Range(payloads[last], algos[last], len(channels[last]), start, start+window)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkSamplesSink = v
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, compressed)
			b.ReportMetric(float64(window), "samples/read")
		})
	})
}

func reportInt16LossyQuality(b *testing.B, original, decoded [][]int16) {
	b.Helper()
	var signal, noise, maxError float64
	var n int
	for ch := range original {
		for i, x := range original[ch] {
			d := float64(x) - float64(decoded[ch][i])
			signal += float64(x) * float64(x)
			noise += d * d
			if math.Abs(d) > maxError {
				maxError = math.Abs(d)
			}
			n++
		}
	}
	b.ReportMetric(math.Sqrt(noise/float64(n)), "rmse")
	b.ReportMetric(100*math.Sqrt(noise/signal), "prd-percent")
	b.ReportMetric(maxError, "max-error")
}

func benchmarkFloat32Codecs(b *testing.B, channels [][]int16, rate float64, window int) {
	floats := make([][]float32, len(channels))
	for ch := range channels {
		floats[ch] = make([]float32, len(channels[ch]))
		for i, v := range channels[ch] {
			floats[ch][i] = float32(v)/10 + float32(i%7-3)*0.007
		}
	}
	for _, cfg := range []struct {
		name  string
		codec codec.BlockCodec
		raw   bool
	}{{"gorilla-raw", 0, true}, {"gorilla-lz4", codec.BlockCodecLZ4, false}, {"gorilla-zstd", codec.BlockCodecZstd, false}, {"gorilla-best", codec.BlockCodecBest, false}} {
		cfg := cfg
		b.Run("float32-lossless/"+cfg.name, func(b *testing.B) {
			payloads := make([][]byte, len(floats))
			algos := make([]uint8, len(floats))
			compressed := 0
			for ch := range floats {
				var err error
				if cfg.raw {
					payloads[ch], err = gorilla.CompressFloat32(floats[ch])
					algos[ch] = uint8(wire.AlgoGorillaXOR)
				} else {
					payloads[ch], algos[ch], err = codec.EncodeFloat32SamplesWithCodec(floats[ch], cfg.codec)
				}
				if err != nil {
					b.Fatal(err)
				}
				compressed += len(payloads[ch])
				decoded, e := codec.DecodeFloat32Samples(payloads[ch], algos[ch], len(floats[ch]))
				if e != nil {
					b.Fatal(e)
				}
				for i := range decoded {
					if math.Float32bits(decoded[i]) != math.Float32bits(floats[ch][i]) {
						b.Fatalf("float32 codec mismatch at channel %d sample %d", ch, i)
					}
				}
			}
			rawBytes := len(floats) * len(floats[0]) * 4
			b.Run("encode", func(b *testing.B) {
				b.SetBytes(int64(rawBytes))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					for _, v := range floats {
						var p []byte
						var e error
						if cfg.raw {
							p, e = gorilla.CompressFloat32(v)
						} else {
							p, _, e = codec.EncodeFloat32SamplesWithCodec(v, cfg.codec)
						}
						if e != nil {
							b.Fatal(e)
						}
						benchmarkPayloadSink = p
					}
				}
				b.StopTimer()
				reportCompressionRatioTyped(b, rawBytes, compressed, 4)
			})
			b.Run("decode-full-all-channels", func(b *testing.B) {
				b.SetBytes(int64(rawBytes))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					for ch, p := range payloads {
						v, e := codec.DecodeFloat32Samples(p, algos[ch], len(floats[ch]))
						if e != nil {
							b.Fatal(e)
						}
						benchmarkFloat32Sink = v
					}
				}
				b.StopTimer()
				reportCompressionRatioTyped(b, rawBytes, compressed, 4)
			})
			b.Run("decode-range-1s-one-channel-full-scan", func(b *testing.B) {
				last := len(floats) - 1
				span := len(floats[last]) - window + 1
				b.SetBytes(int64(window * 4))
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					start := (i * 997) % span
					all, e := codec.DecodeFloat32Samples(payloads[last], algos[last], len(floats[last]))
					if e != nil {
						b.Fatal(e)
					}
					benchmarkFloat32Sink = all[start : start+window]
				}
				b.StopTimer()
				reportCompressionRatioTyped(b, rawBytes, compressed, 4)
				b.ReportMetric(float64(window), "samples/read")
			})
		})
	}
	b.Run("float32-lossy/uv0.1-best", func(b *testing.B) {
		payloads := make([][]byte, len(floats))
		compressed := 0
		for ch := range floats {
			var e error
			payloads[ch], _, e = codec.EncodeFloat32Quantized(floats[ch], .1, codec.BlockCodecBest, rate)
			if e != nil {
				b.Fatal(e)
			}
			compressed += len(payloads[ch])
		}
		rawBytes := len(floats) * len(floats[0]) * 4
		b.Run("encode", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, v := range floats {
					p, _, e := codec.EncodeFloat32Quantized(v, .1, codec.BlockCodecBest, rate)
					if e != nil {
						b.Fatal(e)
					}
					benchmarkPayloadSink = p
				}
			}
			b.StopTimer()
			reportCompressionRatioTyped(b, rawBytes, compressed, 4)
		})
		b.Run("decode-full-all-channels", func(b *testing.B) {
			decoded := make([][]float32, len(floats))
			for ch, p := range payloads {
				var e error
				decoded[ch], e = codec.DecodeFloat32Quantized(p, len(floats[ch]))
				if e != nil {
					b.Fatal(e)
				}
			}
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for ch, p := range payloads {
					v, e := codec.DecodeFloat32Quantized(p, len(floats[ch]))
					if e != nil {
						b.Fatal(e)
					}
					benchmarkFloat32Sink = v
				}
			}
			b.StopTimer()
			reportCompressionRatioTyped(b, rawBytes, compressed, 4)
			reportFloat32LossyQuality(b, floats, decoded)
		})
		b.Run("decode-range-1s-one-channel", func(b *testing.B) {
			last := len(floats) - 1
			span := len(floats[last]) - window + 1
			b.SetBytes(int64(window * 4))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start := (i * 997) % span
				v, e := codec.DecodeFloat32QuantizedRange(payloads[last], len(floats[last]), start, start+window)
				if e != nil {
					b.Fatal(e)
				}
				benchmarkFloat32Sink = v
			}
			b.StopTimer()
			reportCompressionRatioTyped(b, rawBytes, compressed, 4)
			b.ReportMetric(float64(window), "samples/read")
		})
	})
}

func reportFloat32LossyQuality(b *testing.B, original, decoded [][]float32) {
	b.Helper()
	var signal, noise, maxError float64
	var n int
	for ch := range original {
		for i, x := range original[ch] {
			d := float64(x - decoded[ch][i])
			signal += float64(x) * float64(x)
			noise += d * d
			if math.Abs(d) > maxError {
				maxError = math.Abs(d)
			}
			n++
		}
	}
	b.ReportMetric(math.Sqrt(noise/float64(n)), "rmse")
	b.ReportMetric(100*math.Sqrt(noise/signal), "prd-percent")
	b.ReportMetric(maxError, "max-error")
}

var benchmarkFloat32Sink []float32
var benchmarkInt32Sink []int32

func reportCompressionRatioTyped(b *testing.B, rawBytes, compressedBytes, bytesPerSample int) {
	b.Helper()
	b.ReportMetric(float64(rawBytes)/float64(compressedBytes), "ratio")
	b.ReportMetric(float64(compressedBytes)*8/float64(rawBytes/bytesPerSample), "bits/sample")
}

func benchmarkFrameBitPackInt24(b *testing.B, channels [][]int16, window int) {
	values := make([][]int32, len(channels))
	for ch := range channels {
		values[ch] = make([]int32, len(channels[ch]))
		for i, v := range channels[ch] {
			values[ch][i] = int32(v) << 8
		}
	}
	b.Run("int24-lossless/frame-bitpack", func(b *testing.B) {
		payloads := make([][]byte, len(values))
		compressed := 0
		for ch := range values {
			var e error
			payloads[ch], e = framebp.FrameBitPackCompressInt32(values[ch])
			if e != nil {
				b.Fatal(e)
			}
			compressed += len(payloads[ch])
			decoded, e := framebp.FrameBitPackDecompressInt32(payloads[ch], len(values[ch]))
			if e != nil {
				b.Fatal(e)
			}
			for i := range decoded {
				if decoded[i] != values[ch][i] {
					b.Fatalf("frame bitpack mismatch at channel %d sample %d", ch, i)
				}
			}
		}
		rawBytes := len(values) * len(values[0]) * 3
		b.Run("encode", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, v := range values {
					p, e := framebp.FrameBitPackCompressInt32(v)
					if e != nil {
						b.Fatal(e)
					}
					benchmarkPayloadSink = p
				}
			}
			b.StopTimer()
			reportCompressionRatioTyped(b, rawBytes, compressed, 3)
		})
		b.Run("decode-full-all-channels", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for ch, p := range payloads {
					v, e := framebp.FrameBitPackDecompressInt32(p, len(values[ch]))
					if e != nil {
						b.Fatal(e)
					}
					benchmarkInt32Sink = v
				}
			}
			b.StopTimer()
			reportCompressionRatioTyped(b, rawBytes, compressed, 3)
		})
		b.Run("decode-range-1s-one-channel", func(b *testing.B) {
			last := len(values) - 1
			span := len(values[last]) - window + 1
			b.SetBytes(int64(window * 3))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start := (i * 997) % span
				v, e := framebp.FrameBitPackDecompressInt32Range(payloads[last], len(values[last]), start, start+window)
				if e != nil {
					b.Fatal(e)
				}
				benchmarkInt32Sink = v
			}
			b.StopTimer()
			reportCompressionRatioTyped(b, rawBytes, compressed, 3)
			b.ReportMetric(float64(window), "samples/read")
		})
	})
}

func assertInt16Equal(b *testing.B, want, got []int16) {
	b.Helper()
	if len(want) != len(got) {
		b.Fatalf("decoded length %d, want %d", len(got), len(want))
	}
	for i := range want {
		if want[i] != got[i] {
			b.Fatalf("lossless mismatch at sample %d: got %d want %d", i, got[i], want[i])
		}
	}
}
