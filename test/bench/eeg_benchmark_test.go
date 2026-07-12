package bench_test

import (
	"encoding/binary"
	"github.com/eegdb/eegdb-codec/pkg/codec"
	"math"
	"os"
	"strconv"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
)

var (
	benchmarkPayloadSink []byte
	benchmarkSamplesSink []int16
)

// BenchmarkEEGCodecs accepts a real, headerless, interleaved little-endian
// int16 recording through EEGDB_BENCH_INT16. EEGDB_BENCH_CHANNELS and
// EEGDB_BENCH_RATE describe it. Without them, a deterministic EEG-like fixture
// keeps the benchmark runnable in CI.
func BenchmarkEEGCodecs(b *testing.B) {
	channels, rate := loadBenchmarkEEG(b)
	ids := make([]uint16, len(channels))
	for i := range ids {
		ids[i] = uint16(i)
	}
	rawBytes := len(channels) * len(channels[0]) * 2
	window := int(math.Round(rate))
	if window < 1 {
		window = 1
	}
	if window > len(channels[0]) {
		window = len(channels[0])
	}
	rangeChannel := len(channels) - 1
	b.Run("adaptive-rice", func(b *testing.B) {
		payloads := make([][]byte, len(channels))
		compressedBytes := 0
		for ch := range channels {
			var err error
			payloads[ch], err = rice.EncodePredictiveRiceInt16(channels[ch])
			if err != nil {
				b.Fatal(err)
			}
			compressedBytes += len(payloads[ch])
		}
		b.Run("encode", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for _, ch := range channels {
					payload, err := rice.EncodePredictiveRiceInt16(ch)
					if err != nil {
						b.Fatal(err)
					}
					benchmarkPayloadSink = payload
				}
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, compressedBytes)
		})

		b.Run("decode-full-all-channels", func(b *testing.B) {
			decoded := decodeAdaptiveChannels(b, payloads, len(channels[0]), 0, len(channels[0]))
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for ch, payload := range payloads {
					values, err := rice.DecodePredictiveRiceInt16Range(payload, len(channels[ch]), 0, len(channels[ch]))
					if err != nil {
						b.Fatal(err)
					}
					benchmarkSamplesSink = values
				}
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, compressedBytes)
			reportLosslessQuality(b, channels, decoded)
		})

		b.Run("decode-range-1s-one-channel", func(b *testing.B) {
			span := len(channels[0]) - window + 1
			b.SetBytes(int64(window * 2))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start := (i * 997) % span
				values, err := rice.DecodePredictiveRiceInt16Range(payloads[rangeChannel], len(channels[rangeChannel]), start, start+window)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkSamplesSink = values
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, compressedBytes)
			b.ReportMetric(float64(window), "samples/read")
		})
	})
	b.Run("graph-rice", func(b *testing.B) {
		payload, err := codec.EncodeGraphRiceInt16(channels, ids, rate)
		if err != nil {
			b.Fatal(err)
		}
		b.Run("encode", func(b *testing.B) {
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				encoded, err := codec.EncodeGraphRiceInt16(channels, ids, rate)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkPayloadSink = encoded
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, len(payload))
		})

		b.Run("decode-full-all-channels", func(b *testing.B) {
			decoded := decodeGraphChannels(b, payload, len(channels), 0, len(channels[0]))
			b.SetBytes(int64(rawBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for ch := range channels {
					values, err := codec.DecodeGraphRiceInt16Channel(payload, ch, 0, len(channels[ch]))
					if err != nil {
						b.Fatal(err)
					}
					benchmarkSamplesSink = values
				}
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, len(payload))
			reportLosslessQuality(b, channels, decoded)
		})

		b.Run("decode-range-1s-one-channel", func(b *testing.B) {
			span := len(channels[0]) - window + 1
			b.SetBytes(int64(window * 2))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start := (i * 997) % span
				values, err := codec.DecodeGraphRiceInt16Channel(payload, rangeChannel, start, start+window)
				if err != nil {
					b.Fatal(err)
				}
				benchmarkSamplesSink = values
			}
			b.StopTimer()
			reportCompressionRatio(b, rawBytes, len(payload))
			b.ReportMetric(float64(window), "samples/read")
		})
	})
	benchmarkAdditionalEEGCodecs(b, channels, ids, rate, window)
}

func reportCompressionRatio(b *testing.B, rawBytes, compressedBytes int) {
	b.Helper()
	b.ReportMetric(float64(rawBytes)/float64(compressedBytes), "ratio")
	b.ReportMetric(float64(compressedBytes)*8/float64(rawBytes/2), "bits/sample")
}

func decodeAdaptiveChannels(b *testing.B, payloads [][]byte, samples, start, end int) [][]int16 {
	b.Helper()
	decoded := make([][]int16, len(payloads))
	for ch, payload := range payloads {
		var err error
		decoded[ch], err = rice.DecodePredictiveRiceInt16Range(payload, samples, start, end)
		if err != nil {
			b.Fatal(err)
		}
	}
	return decoded
}

func decodeGraphChannels(b *testing.B, payload []byte, channelCount, start, end int) [][]int16 {
	b.Helper()
	decoded := make([][]int16, channelCount)
	for ch := range decoded {
		var err error
		decoded[ch], err = codec.DecodeGraphRiceInt16Channel(payload, ch, start, end)
		if err != nil {
			b.Fatal(err)
		}
	}
	return decoded
}

func reportLosslessQuality(b *testing.B, original, decoded [][]int16) {
	b.Helper()
	var squaredError, maxAbsError float64
	var samples int
	for ch := range original {
		if len(decoded[ch]) != len(original[ch]) {
			b.Fatalf("decoded channel %d length %d, want %d", ch, len(decoded[ch]), len(original[ch]))
		}
		for i, want := range original[ch] {
			d := math.Abs(float64(want) - float64(decoded[ch][i]))
			squaredError += d * d
			if d > maxAbsError {
				maxAbsError = d
			}
			samples++
		}
	}
	b.ReportMetric(math.Sqrt(squaredError/float64(samples)), "rmse")
	b.ReportMetric(maxAbsError, "max-error")
}

func loadBenchmarkEEG(b *testing.B) ([][]int16, float64) {
	path := os.Getenv("EEGDB_BENCH_INT16")
	count, _ := strconv.Atoi(os.Getenv("EEGDB_BENCH_CHANNELS"))
	rate, _ := strconv.ParseFloat(os.Getenv("EEGDB_BENCH_RATE"), 64)
	if path != "" {
		if count <= 0 {
			b.Fatal("EEGDB_BENCH_CHANNELS must be positive")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			b.Fatal(err)
		}
		n := len(data) / 2 / count
		channels := make([][]int16, count)
		for ch := range channels {
			channels[ch] = make([]int16, n)
		}
		for i := 0; i < n; i++ {
			for ch := 0; ch < count; ch++ {
				off := (i*count + ch) * 2
				channels[ch][i] = int16(binary.LittleEndian.Uint16(data[off : off+2]))
			}
		}
		if rate <= 0 {
			rate = 256
		}
		return channels, rate
	}
	const samples, fixtureChannels = 4096, 19
	channels := make([][]int16, fixtureChannels)
	for ch := range channels {
		channels[ch] = make([]int16, samples)
		for i := range channels[ch] {
			base := 500*math.Sin(2*math.Pi*10*float64(i)/256) + 100*math.Sin(2*math.Pi*2*float64(i)/256)
			channels[ch][i] = int16(base*(1+.02*float64(ch)) + float64((i*17+ch*31)%13-6))
		}
	}
	return channels, 256
}
