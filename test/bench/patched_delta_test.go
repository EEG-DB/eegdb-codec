package bench_test

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/framebp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
)

// Experimental format, intentionally kept out of the production registry:
// first:int32, count:uint32, lowWidth:uint8, exceptionCount:uint32,
// packed ZigZag low bits, then (position gap, high bits) unsigned varints.
func encodePatchedDelta(samples []int32) []byte {
	values := make([]uint64, len(samples)-1)
	for i := range values {
		d := int64(samples[i+1]) - int64(samples[i])
		values[i] = uint64(d<<1) ^ uint64(d>>63)
	}
	bestWidth, bestSize := 0, math.MaxInt
	for width := 0; width <= 32; width++ {
		size, previous := 13+(len(values)*width+7)/8, -1
		for i, value := range values {
			if high := value >> width; high != 0 {
				size += uvarintBytes(uint64(i-previous-1)) + uvarintBytes(high)
				previous = i
			}
		}
		if size < bestSize {
			bestWidth, bestSize = width, size
		}
	}
	out := make([]byte, 13+(len(values)*bestWidth+7)/8, bestSize)
	binary.LittleEndian.PutUint32(out, uint32(samples[0]))
	binary.LittleEndian.PutUint32(out[4:], uint32(len(samples)))
	out[8] = byte(bestWidth)
	previous, exceptions := -1, uint32(0)
	for i, value := range values {
		for bit := 0; bit < bestWidth; bit++ {
			pos := i*bestWidth + bit
			out[13+pos/8] |= byte((value>>bit)&1) << (pos % 8)
		}
		if high := value >> bestWidth; high != 0 {
			out = binary.AppendUvarint(out, uint64(i-previous-1))
			out = binary.AppendUvarint(out, high)
			previous, exceptions = i, exceptions+1
		}
	}
	binary.LittleEndian.PutUint32(out[9:], exceptions)
	return out
}

func uvarintBytes(value uint64) int { return max(1, (bits.Len64(value)+6)/7) }

func decodePatchedDelta(data []byte) ([]int32, error) {
	if len(data) < 13 {
		return nil, fmt.Errorf("short header")
	}
	n, width := int(binary.LittleEndian.Uint32(data[4:])), int(data[8])
	if n < 1 || width > 32 || n > 1<<20 {
		return nil, fmt.Errorf("invalid shape")
	}
	end := 13 + ((n-1)*width+7)/8
	if end > len(data) {
		return nil, fmt.Errorf("short packed data")
	}
	values := make([]uint64, n-1)
	for i := range values {
		for bit := 0; bit < width; bit++ {
			pos := i*width + bit
			values[i] |= uint64((data[13+pos/8]>>(pos%8))&1) << bit
		}
	}
	tail, previous := data[end:], -1
	for remaining := binary.LittleEndian.Uint32(data[9:]); remaining > 0; remaining-- {
		gap, used := binary.Uvarint(tail)
		if used <= 0 || gap >= uint64(n) {
			return nil, fmt.Errorf("invalid gap")
		}
		tail = tail[used:]
		high, used := binary.Uvarint(tail)
		if used <= 0 {
			return nil, fmt.Errorf("invalid high bits")
		}
		tail = tail[used:]
		previous += int(gap) + 1
		if previous >= len(values) {
			return nil, fmt.Errorf("invalid position")
		}
		values[previous] |= high << width
	}
	if len(tail) != 0 {
		return nil, fmt.Errorf("trailing bytes")
	}
	out := make([]int32, n)
	out[0] = int32(binary.LittleEndian.Uint32(data))
	for i, value := range values {
		d := int64(value>>1) ^ -int64(value&1)
		out[i+1] = int32(int64(out[i]) + d)
	}
	return out, nil
}

func TestPatchedDeltaRoundTrip(t *testing.T) {
	for _, samples := range [][]int32{{0}, {10, 10, 10}, {-8388608, 8388607, -8388608}, {0, 1, 2, 3, 1000000, 4, 5}, {-32768, 32767, 0, -1}} {
		got, err := decodePatchedDelta(encodePatchedDelta(samples))
		if err != nil || !equalInt32(samples, got) {
			t.Fatalf("round trip %v: %v", samples, err)
		}
	}
}

func TestRealEDFPatchedDelta(t *testing.T) {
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
			channels, sourceBits, rate, err := readDigitalEDF(path)
			if err != nil {
				t.Fatal(err)
			}
			alphabet := make(map[int32]struct{})
			for _, value := range channels[0] {
				alphabet[value] = struct{}{}
			}
			keys := make([]int, 0, len(alphabet))
			for value := range alphabet {
				keys = append(keys, int(value))
			}
			sort.Ints(keys)
			t.Logf("channel0 distinct=%d min=%d max=%d first values=%v", len(keys), keys[0], keys[len(keys)-1], keys[:min(12, len(keys))])
			var sizes [4]int64
			var count, blocks, maxWidths, p90Widths, p99Widths, exceptions int64
			var gcdSavings, zeroDeltas int64
			var chunkEntropy float64
			step := max(1, int(math.Round(rate)))
			for _, channel := range channels {
				for start := 0; start < len(channel); start += step {
					samples := channel[start:min(start+step, len(channel))]
					patched := encodePatchedDelta(samples)
					decoded, err := decodePatchedDelta(patched)
					if err != nil || !equalInt32(samples, decoded) {
						t.Fatal("patched round trip", err)
					}
					var delta, predictive []byte
					if sourceBits == 16 {
						v := make([]int16, len(samples))
						for i, x := range samples {
							v[i] = int16(x)
						}
						delta, err = deltabp.DeltaBitPackCompress(v)
						if err == nil {
							predictive, err = rice.EncodePredictiveRiceInt16(v)
						}
					} else {
						delta, err = deltabp.DeltaBitPackCompressInt32(samples)
						if err == nil {
							predictive, err = rice.EncodePredictiveRiceInt32(samples)
						}
					}
					if err != nil {
						t.Fatal(err)
					}
					frame, err := framebp.FrameBitPackCompressInt32(samples)
					if err != nil {
						t.Fatal(err)
					}
					for i, size := range []int{len(delta), len(predictive), len(patched), len(frame)} {
						sizes[i] += int64(size)
					}
					widths := make([]int, len(samples)-1)
					hist := make(map[int64]uint64)
					var divisor uint64
					for i := range widths {
						d := int64(samples[i+1]) - int64(samples[i])
						hist[d]++
						if d < 0 {
							d = -d
						}
						if d == 0 {
							zeroDeltas++
						}
						a, b := divisor, uint64(d)
						for b != 0 {
							a, b = b, a%b
						}
						divisor = a
						widths[i] = bits.Len64(uint64(d))
						if d != 0 {
							widths[i]++
						}
					}
					sort.Ints(widths)
					if len(widths) > 0 {
						if divisor > 0 {
							gcdSavings += int64(bits.TrailingZeros64(divisor)) * int64(len(widths))
						}
						maxWidths += int64(widths[len(widths)-1])
						p90Widths += int64(widths[(len(widths)-1)*90/100])
						p99Widths += int64(widths[(len(widths)-1)*99/100])
						chunkEntropy += histogramEntropy(hist) * float64(len(widths))
					}
					exceptions += int64(binary.LittleEndian.Uint32(patched[9:]))
					count += int64(len(samples))
					blocks++
				}
			}
			t.Logf("blocks=%d avg signed delta widths max/P90/P99=%.2f/%.2f/%.2f chunk-H(delta)=%.4f patched exceptions=%.3f%%", blocks, float64(maxWidths)/float64(blocks), float64(p90Widths)/float64(blocks), float64(p99Widths)/float64(blocks), chunkEntropy/float64(count-blocks), 100*float64(exceptions)/float64(count-blocks))
			t.Logf("zero deltas=%.3f%% removable common low bits=%.4f bit/sample (before metadata)", 100*float64(zeroDeltas)/float64(count-blocks), float64(gcdSavings)/float64(count))
			for i, name := range []string{"delta", "rice", "patched", "frame"} {
				t.Logf("%s payload=%d B bps=%.4f", name, sizes[i], 8*float64(sizes[i])/float64(count))
			}
		})
	}
}
