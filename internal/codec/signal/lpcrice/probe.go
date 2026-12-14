package lpcrice

import "math"

// EstimateBytes probes separated contiguous runs. Never correlate the last
// sample of one run with the first of the next. The recursion predicts
// residual power without quantizing predictors or producing residual streams.
func EstimateBytes[T int16 | int32](x []T, partitions int) int {
	return estimate(x, partitions, 0)
}

// EstimateRelative compares fitted and fixed predictors on identical samples.
// fixedBits is the fixed predictor estimate in thousandths of a bit per sample.
func EstimateRelative[T int16 | int32](x []T, partitions, fixedBits int) int {
	return estimate(x, partitions, fixedBits)
}

func estimate[T int16 | int32](x []T, partitions, fixedBits int) int {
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
		addAutocorrelation(r[:], v[:n])
	}
	var rec coefficientRecursion
	best := math.MaxInt
	var model coefficientRecursion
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
		if size < best {
			best, model = size, rec
		}
	}
	if best == math.MaxInt {
		return 0
	}
	if fixedBits > 0 && len(x) >= 1024 {
		if size := relativeCost(x, partitions, fixedBits, model); size > 0 {
			return size
		}
	}
	return best
}

// Compare paired residuals rather than extrapolating absolute power
// from the endpoints. Include each run's own predictor history and DC bias.
func relativeCost[T int16 | int32](x []T, parts, fixedBits int, model coefficientRecursion) int {
	const runs, width = 4, 64
	order := model.order
	var coefficients [12]int16
	q, ok := quantizeInto(model.current[:], coefficients[:order])
	if !ok {
		return 0
	}
	var sums [5]uint64
	for j := 0; j < runs; j++ {
		start := (2*j+1)*len(x)/(2*runs) - width/2
		var a [width + 12]int32
		var sum int64
		for i, v := range x[start-12 : start+width] {
			a[i] = int32(v)
			sum += int64(v)
		}
		bias := int32(sum / int64(len(a)))
		for i := 12; i < len(a); i++ {
			v, u, w := int64(a[i]), int64(a[i-1]), int64(a[i-2])
			sums[0] += zigZagEncode(v)
			sums[1] += zigZagEncode(v - u)
			sums[2] += zigZagEncode(v - 2*u + w)
			sums[3] += zigZagEncode(v - 3*u + 3*w - int64(a[i-3]))
			sums[4] += zigZagEncode(v - predict(a[:], i, bias, q))
		}
	}
	const count = runs * width
	cost := func(sum uint64) int {
		k := 0
		for sum > 2*count {
			k++
			sum >>= 1
		}
		return (k+1)*1000 + int(sum)*1000/count
	}
	delta := cost(sums[4]) - cost(min(sums[0], sums[1], sums[2], sums[3]))
	return lpcHeaderSize + parts*(lpcPartitionHeader+6*order) + (max(1000, fixedBits+delta)*max(0, len(x)-parts*order)+7999)/8000
}

// Accumulate four independent lags together, preserving summation order
// within each lag so rounding cannot change predictor selection.
func addAutocorrelation(r, values []float64) {
	n := min(len(r), len(values))
	lag := 0
	for ; lag+4 <= n; lag += 4 {
		right := values[lag:]
		var a, b, c, d float64
		i := 0
		for ; i+3 < len(right); i++ {
			v := values[i]
			a += v * right[i]
			b += v * right[i+1]
			c += v * right[i+2]
			d += v * right[i+3]
		}
		a += values[i] * right[i]
		a += values[i+1] * right[i+1]
		a += values[i+2] * right[i+2]
		b += values[i] * right[i+1]
		b += values[i+1] * right[i+2]
		c += values[i] * right[i+2]
		r[lag] += a
		r[lag+1] += b
		r[lag+2] += c
		r[lag+3] += d
	}
	for ; lag < n; lag++ {
		var dot float64
		for i, v := range values[lag:] {
			dot += values[i] * v
		}
		r[lag] += dot
	}
}
