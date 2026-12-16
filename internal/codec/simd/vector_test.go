package simd

import (
	"bytes"
	"encoding/binary"
	"math/rand"
	"testing"
)

func checkStats[T int16 | int32](t *testing.T, x []T, stats func([]T) (uint64, uint64, bool)) {
	t.Helper()
	var zig, raw uint64
	for i := 1; i < len(x); i++ {
		d := int64(x[i]) - int64(x[i-1])
		zig |= uint64(d<<1 ^ d>>63)
		raw |= uint64(d)
	}
	a, b, ok := stats(x)
	if !ok || a != zig || b != raw {
		t.Fatalf("stats at n=%d: got %x/%x want %x/%x", len(x), a, b, zig, raw)
	}
}

func checkPredictors(t *testing.T, y []int32) {
	t.Helper()
	buf := make([]uint64, len(y)+1)
	buf[0], buf[len(y)] = 17, 29
	dst := buf[1:len(y)]
	sum, ok := PredictPrevious(y, dst)
	if !ok || buf[0] != 17 || buf[len(y)] != 29 {
		t.Fatal("predictor dispatch or bounds")
	}
	for i, v := range dst {
		d := int64(y[i+1]) - int64(y[i])
		if v != uint64(d<<1^d>>63) {
			t.Fatalf("predictor n=%d i=%d", len(y), i)
		}
		sum -= v
	}
	if sum != 0 {
		t.Fatal("residual sum")
	}
	for _, quadratic := range []bool{false, true} {
		sum, ok := PredictHigher(y, dst, quadratic)
		if !ok || buf[0] != 17 || buf[len(y)] != 29 {
			t.Fatal("higher predictor bounds")
		}
		for i := 1; i < len(y); i++ {
			d := int64(y[i]) - int64(y[i-1])
			if i >= 2 {
				d -= int64(y[i-1]) - int64(y[i-2])
			}
			if i >= 3 && quadratic {
				d -= int64(y[i-1]) - 2*int64(y[i-2]) + int64(y[i-3])
			}
			if dst[i-1] != uint64(d<<1^d>>63) {
				t.Fatalf("order n=%d i=%d quadratic=%v", len(y), i, quadratic)
			}
			sum -= dst[i-1]
		}
		if sum != 0 {
			t.Fatal("higher residual sum")
		}
	}
}

func TestVectorKernels(t *testing.T) {
	if !enabled {
		t.Skip("AVX2 disabled")
	}
	rng := rand.New(rand.NewSource(20261216))
	for n := 33; n <= 300; n++ {
		x, y := make([]int16, n), make([]int32, n)
		for i := range x {
			x[i] = int16(rng.Uint32())
			y[i] = int32(rng.Uint32())
		}
		y[0], y[1] = -1<<31, 1<<31-1
		checkStats(t, x, Stats16)
		checkStats(t, y, Stats32)
		checkPredictors(t, y)
		for _, width := range []uint{8, 16} {
			for i := range x {
				x[i] = int16(rng.Intn(1 << (width - 1)))
			}
			size := (n - 1) * int(width) / 8
			buf := make([]byte, size+1)
			buf[size] = 123
			if !Pack16(buf[:size], x, width) || buf[size] != 123 {
				t.Fatal("packing bounds")
			}
			for i := 1; i < n; i++ {
				d := x[i] - x[i-1]
				if width == 8 && buf[i-1] != byte(d) || width == 16 && binary.LittleEndian.Uint16(buf[(i-1)*2:]) != uint16(d) {
					t.Fatalf("pack %d n=%d i=%d", width, n, i)
				}
			}
		}
	}
}

// Random full-width residuals quickly saturate the OR reductions. Isolate
// every lane with one impulse, including the shared endpoints and the tail.
func TestVectorBoundaries(t *testing.T) {
	if !enabled {
		t.Skip("AVX2 disabled")
	}
	for _, n := range []int{33, 34, 40, 48, 49, 50} {
		a, b := make([]int16, n+1), make([]int32, n+1)
		for _, offset := range []int{0, 1} {
			x, y := a[offset:offset+n], b[offset:offset+n]
			for _, slope := range []int{0, 4, -4} {
				for i := range x {
					x[i] = int16(i * slope)
					y[i] = int32(i*slope) << 20
				}
				checkStats(t, x, Stats16)
				checkStats(t, y, Stats32)
				checkPredictors(t, y)
			}
			clear(x)
			clear(y)
			for i := range x {
				x[i], y[i] = -1<<15, -1<<31
				checkStats(t, x, Stats16)
				checkStats(t, y, Stats32)
				checkPredictors(t, y)
				x[i], y[i] = 0, 0
			}
		}
	}
}

func TestVectorPackSignedLimits(t *testing.T) {
	if !enabled {
		t.Skip("AVX2 disabled")
	}
	for _, width := range []uint{8, 16} {
		minimum := int16(-1 << (width - 1))
		for _, n := range []int{33, 34, 48, 49, 50} {
			x := make([]int16, n+1)[1:]
			size := (n - 1) * int(width) / 8
			buf := bytes.Repeat([]byte{0xa5}, size+2)
			out := buf[1 : size+1]
			for pos := 1; pos < n; pos++ {
				// A negative minimum followed by a positive maximum and
				// +1. The immediate inverse of minimum would not fit.
				clear(x)
				x[pos] = minimum
				if pos+1 < n {
					x[pos+1] = -1
				}
				if !Pack16(out, x, width) || buf[0] != 0xa5 || buf[size+1] != 0xa5 {
					t.Fatalf("pack bounds n=%d width=%d pos=%d", n, width, pos)
				}
				for i := 1; i < n; i++ {
					d := x[i] - x[i-1]
					if (width == 8 && out[i-1] != byte(d)) || (width == 16 && binary.LittleEndian.Uint16(out[2*(i-1):]) != uint16(d)) {
						t.Fatalf("pack signed limit n=%d width=%d pos=%d i=%d", n, width, pos, i)
					}
				}
			}
			clear(buf)
			if Pack16(out[:size-1], x, width) || !bytes.Equal(buf, make([]byte, len(buf))) {
				t.Fatal("accepted or wrote short destination")
			}
		}
	}
}
