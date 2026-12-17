package rans

import (
	"encoding/binary"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
)

func check[T pcm](t *testing.T, x []T) []byte {
	t.Helper()
	data := EncodeIfSmaller(x, 0)
	if data == nil {
		t.Fatalf("no candidate for %d samples", len(x))
	}
	if EncodeIfSmaller(x, len(data)) != nil {
		t.Fatal("accepted a tie")
	}
	if !slices.Equal(EncodeIfSmaller(x, len(data)+1), data) {
		t.Fatal("lost a smaller candidate")
	}
	for _, span := range [][2]int{{0, len(x)}, {0, 0}, {1, 2}, {len(x) - 1, len(x)}, {len(x), len(x)}, {len(x) / 3, len(x) * 2 / 3}, {0, min(frameSize+1, len(x))}} {
		lo, hi := span[0], span[1]
		got, err := DecodeRange[T](data, len(x), lo, hi)
		if err != nil || !slices.Equal(got, x[lo:hi]) {
			t.Fatalf("decode %d samples [%d,%d): %v", len(x), lo, hi, err)
		}
	}
	return data
}

func TestRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 7))
	for _, n := range []int{256, 257, 1024, 2047, 2048, 2049, 2050, 4096, 8193} {
		x := make([]int16, n)
		y := make([]int32, n)
		for i := range x {
			x[i] = int16(r.IntN(7) - 3)
			y[i] = int32(r.IntN(50000) - 1200000)
		}
		x[31], x[32], x[33] = -32768, 32767, -32768
		y[31], y[32], y[33] = -8388608, 8388607, -8388608
		check(t, x)
		check(t, y)
	}
}

func TestPredictorsAndSavings(t *testing.T) {
	x := make([]int16, 8192)
	for i := range x {
		x[i] = int16(i - 5000)
	}
	data := check(t, x)
	if data[3]&16 == 0 {
		t.Fatal("expected order two")
	}
	clear(x)
	for i := 1; i < len(x); i++ {
		x[i] = x[i-1]
		if i%47 == 0 {
			x[i]++
		}
	}
	data = check(t, x)
	if data[3]&16 != 0 {
		t.Fatal("expected order one")
	}
	baseline, err := rice.EncodePredictiveRiceInt16(x)
	if err != nil || len(data) >= len(baseline) {
		t.Fatalf("rANS=%d, Rice=%d, %v", len(data), len(baseline), err)
	}
	t.Logf("sparse increments: rANS=%d Rice=%d", len(data), len(baseline))
}

func TestChunkBound(t *testing.T) {
	x := make([]int16, maxSamples+1)
	if EncodeIfSmaller(x, 0) != nil {
		t.Fatal("oversized chunk")
	}
	data := EncodeIfSmaller(x[:maxSamples], 0)
	if data == nil {
		t.Fatal("maximum chunk rejected")
	}
	if got, err := DecodeRange[int16](data, maxSamples, maxSamples-2, maxSamples); err != nil || len(got) != 2 {
		t.Fatal(err)
	}
	// Malformed length must fail before an output allocation, even for a range.
	binary.LittleEndian.PutUint32(data[4:], maxSamples+1)
	if _, err := DecodeRange[int16](data, maxSamples+1, 0, 1); err == nil {
		t.Fatal("oversized length")
	}
}

func TestSkip(t *testing.T) {
	x := make([]int32, 4096)
	if EncodeIfSmaller(x[:255], 0) != nil || EncodeIfSmaller(x, 8) != nil {
		t.Fatal("tiny candidate")
	}
	x[32] = 1 << 23
	if EncodeIfSmaller(x, 0) != nil {
		t.Fatal("not int24")
	}
	r := rand.New(rand.NewPCG(5, 1))
	for i := range x {
		x[i] = int32(r.IntN(1<<24)) - 1<<23
	}
	if EncodeIfSmaller(x, 0) != nil {
		t.Fatal("wide noise")
	}
}

func TestInvalidAndIndependentFrames(t *testing.T) {
	x := make([]int16, 4096)
	x[128] = 32767
	data := check(t, x)
	for i := range data {
		if _, err := DecodeRange[int16](data[:i], len(x), 0, len(x)); err == nil {
			t.Fatalf("truncation at %d", i)
		}
	}
	for _, span := range [][2]int{{0, len(x) + 1}, {-1, 0}, {2, 1}} {
		if _, err := DecodeRange[int16](data, len(x), span[0], span[1]); err == nil {
			t.Fatal("range")
		}
	}
	if _, err := DecodeRange[int32](data, len(x), 0, 1); err == nil {
		t.Fatal("width")
	}
	if _, err := DecodeRange[int16](data, len(x)-1, 0, 1); err == nil {
		t.Fatal("count")
	}
	// The last frame is constant, so it has only a seed and a state.
	binary.LittleEndian.PutUint32(data[len(data)-4:], 0)
	if _, err := DecodeRange[int16](data, len(x), 0, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := DecodeRange[int16](data, len(x), 2047, 2049); err == nil {
		t.Fatal("damaged state")
	}
}

func FuzzDecode(f *testing.F) {
	x := make([]int32, 4096)
	for i := range x {
		x[i] = int32(i % 77)
	}
	f.Add(EncodeIfSmaller(x, 0))
	f.Fuzz(func(t *testing.T, data []byte) { _, _ = DecodeRange[int32](data, len(x), 1, 4095) })
}

func BenchmarkStationary(b *testing.B) {
	r := rand.New(rand.NewPCG(2, 3))
	x := make([]int16, 8192)
	for i := 1; i < len(x); i++ {
		x[i] = x[i-1] + int16(r.NormFloat64()*8)
	}
	riceBytes, err := rice.EncodePredictiveRiceInt16(x)
	if err != nil {
		b.Fatal(err)
	}
	data := EncodeIfSmaller(x, 0)
	if data == nil {
		b.Fatal("missing candidate")
	}
	b.Logf("8192 samples: rANS=%d Rice=%d", len(data), len(riceBytes))
	b.Run("encode", func(b *testing.B) {
		b.SetBytes(int64(len(x) * 2))
		b.ReportAllocs()
		for b.Loop() {
			EncodeIfSmaller(x, 0)
		}
	})
	b.Run("decode", func(b *testing.B) {
		b.SetBytes(int64(len(x) * 2))
		b.ReportAllocs()
		for b.Loop() {
			DecodeRange[int16](data, len(x), 0, len(x))
		}
	})
	b.Run("skip", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			EncodeIfSmaller(x, 1000)
		}
	})
}
