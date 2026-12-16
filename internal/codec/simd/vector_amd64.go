//go:build amd64 && !purego

// Package simd contains optional accelerated kernels for integer samples.
// All calls use exact arithmetic and require the same results as scalar Go.
package simd

import "golang.org/x/sys/cpu"

var enabled = cpu.X86.HasAVX2

//go:noescape
func stats16AVX2(src *int16, n int, out *[16]uint32)

//go:noescape
func stats32AVX2(src *int32, n int, out *[8]uint64)

//go:noescape
func pack8AVX2(dst *byte, src *int16, n int)

//go:noescape
func pack16AVX2(dst *byte, src *int16, n int)

//go:noescape
func previousAVX2(src *int32, dst *uint64, n int, sums *[4]uint64)

// Stats16 computes OR reductions of ZigZag and signed differences.
// A vector of eight differences consumes nine samples with a shared endpoint.
func Stats16(x []int16) (uint64, uint64, bool) {
	if !enabled || len(x) < 33 {
		return 0, 0, false
	}
	n := (len(x) - 1) &^ 7
	var lanes [16]uint32
	stats16AVX2(&x[0], n, &lanes)
	var zig, raw uint32
	for i := 0; i < 8; i++ {
		zig |= lanes[i]
		raw |= lanes[8+i]
	}
	return tail(x[n:], uint64(zig), uint64(int64(int32(raw))))
}

func Stats32(x []int32) (uint64, uint64, bool) {
	if !enabled || len(x) < 33 {
		return 0, 0, false
	}
	n := (len(x) - 1) &^ 3
	var lanes [8]uint64
	stats32AVX2(&x[0], n, &lanes)
	return tail(x[n:], lanes[0]|lanes[1]|lanes[2]|lanes[3], lanes[4]|lanes[5]|lanes[6]|lanes[7])
}

func tail[T int16 | int32](x []T, zig, raw uint64) (uint64, uint64, bool) {
	for i := 1; i < len(x); i++ {
		d := int64(x[i]) - int64(x[i-1])
		zig |= uint64(d<<1 ^ d>>63)
		raw |= uint64(d)
	}
	return zig, raw, true
}

// Pack16 uses the previously proved signed width to narrow exact differences.
// Only byte-aligned layouts use this path. The scalar packer handles others.
func Pack16(dst []byte, x []int16, width uint) bool {
	if !enabled || len(x) < 33 {
		return false
	}
	n := (len(x) - 1) &^ 15
	switch width {
	case 8:
		if len(dst) < len(x)-1 {
			return false
		}
		pack8AVX2(&dst[0], &x[0], n)
		for i := n; i < len(x)-1; i++ {
			dst[i] = byte(x[i+1] - x[i])
		}
	case 16:
		if len(dst)/2 < len(x)-1 {
			return false
		}
		pack16AVX2(&dst[0], &x[0], n)
		for i := n; i < len(x)-1; i++ {
			v := x[i+1] - x[i]
			dst[i*2] = byte(v)
			dst[i*2+1] = byte(v >> 8)
		}
	default:
		return false
	}
	return true
}

// PredictPrevious emits the first-order Rice residues and their sum.
// Widen before subtraction for full INT32 and graph prediction residuals.
func PredictPrevious(x []int32, dst []uint64) (uint64, bool) {
	if !enabled || len(x) < 33 || len(dst) != len(x)-1 {
		return 0, false
	}
	n := len(dst) &^ 3
	var sums [4]uint64
	previousAVX2(&x[0], &dst[0], n, &sums)
	sum := sums[0] + sums[1] + sums[2] + sums[3]
	for i := n; i < len(dst); i++ {
		d := int64(x[i+1]) - int64(x[i])
		v := uint64(d<<1 ^ d>>63)
		dst[i] = v
		sum += v
	}
	return sum, true
}

//go:noescape
func linearAVX2(src *int32, dst *uint64, n int, sums *[4]uint64)

//go:noescape
func quadraticAVX2(src *int32, dst *uint64, n int, sums *[4]uint64)

// PredictHigher uses a first difference for the first residual, then a
// second difference, before starting third differences when requested.
func PredictHigher(x []int32, dst []uint64, quadratic bool) (uint64, bool) {
	if !enabled || len(x) < 33 || len(dst) != len(x)-1 {
		return 0, false
	}
	fold := func(v int64) uint64 { return uint64(v<<1 ^ v>>63) }
	dst[0] = fold(int64(x[1]) - int64(x[0]))
	sum := dst[0]
	var lanes [4]uint64
	start := 2
	if quadratic {
		start = 3
		dst[1] = fold(int64(x[2]) - 2*int64(x[1]) + int64(x[0]))
		sum += dst[1]
	}
	n := (len(x) - start) &^ 3
	if quadratic {
		quadraticAVX2(&x[0], &dst[start-1], n, &lanes)
	} else {
		linearAVX2(&x[0], &dst[start-1], n, &lanes)
	}
	sum += lanes[0] + lanes[1] + lanes[2] + lanes[3]
	for i := start + n; i < len(x); i++ {
		d := int64(x[i]) - 2*int64(x[i-1]) + int64(x[i-2])
		if quadratic {
			d -= int64(x[i-1]) - 2*int64(x[i-2]) + int64(x[i-3])
		}
		dst[i-1] = fold(d)
		sum += dst[i-1]
	}
	return sum, true
}
