package lpcrice

import "math"

// EstimateBytes probes separated contiguous runs. Never correlate the last
// sample of one run with the first of the next. The recursion predicts
// residual power without quantizing predictors or producing residual streams.
func EstimateBytes[T int16 | int32](x []T, partitions int) int {
	const order = 12
	const run = 512
	if len(x) < order*2 || partitions < 1 {
		return 0
	}
	n := min(run, len(x))
	runs := min(2, len(x)/n)
	var r [order + 1]float64
	for j := 0; j < runs; j++ {
		start := j * (len(x) - n) / max(1, runs-1)
		var v [run]float64
		var sum int64
		for _, a := range x[start : start+n] {
			sum += int64(a)
		}
		mean := float64(sum) / float64(n)
		for i, a := range x[start : start+n] {
			v[i] = float64(a) - mean
		}
		for lag := range r {
			var dot float64
			left, right := v[:n-lag], v[lag:n]
			for i, a := range left {
				dot += a * right[i]
			}
			r[lag] += dot
		}
	}
	var rec coefficientRecursion
	best := math.MaxInt
	for _, k := range []int{2, 4, 8, 12} {
		if !rec.advance(r[:], k) {
			break
		}
		// A centered Gaussian of standard deviation sigma has E|X| =
		// sqrt(2/pi)*sigma. ZigZag approximately doubles that magnitude.
		mean := math.Sqrt(8 / math.Pi * rec.errorPower / float64(n*runs))
		bits := math.Inf(1)
		for b := 0; b <= 24; b++ {
			bits = min(bits, float64(b)+1+max(0, mean-.5+.5/float64(uint64(1)<<b)))
			mean *= .5
			if mean < .5 {
				break
			}
		}
		size := lpcHeaderSize + partitions*(lpcPartitionHeader+6*k) + int(math.Ceil(bits*float64(max(0, len(x)-partitions*k))/8))
		best = min(best, size)
	}
	if best == math.MaxInt {
		return 0
	}
	return best
}
