package rice

import (
	"encoding/binary"
	"errors"
)

// k=63 is reserved for unsigned varint pairs (zero count, nonzero ZigZag
// residual). A final run can omit the residual. Empty means all zero.
const sparseK uint8 = 63

// Reject noisy inputs cheaply before revisiting a partition. Predictor
// warm-up is deliberately excluded from this probe but included in the cost.
func sparseCandidate(samples []int32, p uint8) bool {
	misses := 0
	for j := 0; j < 8; j++ {
		i := 3 + j*(len(samples)-4)/7
		if ricePrediction(samples, i, p) != int64(samples[i]) {
			misses++
			if misses == 4 {
				return false
			}
		}
	}
	return true
}

func considerSparse(samples []int32, best ricePartitionPlan, maxBits uint64) ricePartitionPlan {
	for _, p := range []uint8{ricePredictPrevious, ricePredictLinear, ricePredictQuadratic, ricePredictZero} {
		if !sparseCandidate(samples, p) {
			continue
		}
		// Ties in byte length retain the conventional Rice stream.
		limit := min((best.bits-1)/8, maxBits/8)
		size := sparseCodes(nil, samples, p, limit)
		if size <= limit {
			best = ricePartitionPlan{predictor: p, k: sparseK, bits: size * 8}
			if size == 0 {
				break
			}
		}
	}
	return best
}

// Count and write use the same run boundaries, with no extra residual buffer.
func sparseCodes(dst []byte, samples []int32, p uint8, limit uint64) uint64 {
	var gap, size uint64
	for i := 1; i < len(samples); i++ {
		diff := int64(samples[i]) - ricePrediction(samples, i, p)
		if diff == 0 {
			gap++
			continue
		}
		v := zigZagEncode64(diff)
		if dst == nil {
			size += uint64(riceUvarintSize(gap) + riceUvarintSize(v))
			if size > limit {
				return size
			}
		} else {
			size += uint64(binary.PutUvarint(dst[size:], gap))
			size += uint64(binary.PutUvarint(dst[size:], v))
		}
		gap = 0
	}
	if size > 0 && gap > 0 {
		if dst == nil {
			size += uint64(riceUvarintSize(gap))
		} else {
			size += uint64(binary.PutUvarint(dst[size:], gap))
		}
	}
	return size
}

var errSparse = errors.New("invalid sparse Rice partition")

func decodeSparse[T int16 | int32](out []T, data []byte, first int32, p uint8, count, lo, hi int) ([]T, error) {
	if count < 32 || int32(T(first)) != first {
		return nil, errSparse
	}
	if lo == 0 && hi > 0 {
		out = append(out, T(first))
	}
	prev, older, oldest := int64(first), int64(first), int64(first)
	next := 0
	if len(data) == 0 {
		next = count
	}
	var residual int64
	for i := 1; i < count; i++ {
		if i > next {
			gap, n := binary.Uvarint(data)
			if n <= 0 || n != riceUvarintSize(gap) || gap > uint64(count-i) {
				return nil, errSparse
			}
			data = data[n:]
			next = i + int(gap)
			if next < count {
				v, n := binary.Uvarint(data)
				if n <= 0 || n != riceUvarintSize(v) || v == 0 || v >= 1<<35 {
					return nil, errSparse
				}
				data = data[n:]
				residual = zigZagDecode64(v)
			} else if i == 1 {
				return nil, errSparse
			}
		}
		value := prev
		switch p {
		case ricePredictZero:
			value = 0
		case ricePredictLinear:
			value = 2*prev - older
		case ricePredictQuadratic:
			if i <= 2 {
				value = 2*prev - older
			} else {
				value = 3*(prev-older) + oldest
			}
		}
		if i == next {
			value += residual
		}
		if int64(T(value)) != value {
			return nil, errSparse
		}
		if i >= lo && i < hi {
			out = append(out, T(value))
		}
		oldest, older, prev = older, prev, value
	}
	if len(data) != 0 {
		return nil, errSparse
	}
	return out, nil
}
