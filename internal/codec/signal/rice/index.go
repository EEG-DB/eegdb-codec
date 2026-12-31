package rice

import "fmt"

// Index validates framing once and keeps only partition boundaries.
// The caller owns the immutable input until the last range read.
type Index struct {
	payload         []byte
	samples, stride int
	offsets         []int
}

func NewIndex(payload []byte, n int) (Index, error) {
	stride, count, err := partitionHeader(payload, n)
	if err != nil {
		return Index{}, err
	}
	offsets := make([]int, count+1)
	offsets[0] = riceHeaderSize
	for i := 0; i < count; i++ {
		pos, size, _, _, _, err := partitionAt(payload, offsets[i], i)
		if err != nil {
			return Index{}, err
		}
		offsets[i+1] = pos + size
	}
	if offsets[count] != len(payload) {
		return Index{}, fmt.Errorf("trailing predictive rice data")
	}
	return Index{payload, n, stride, offsets}, nil
}

func (x *Index) IndexBytes() int { return 8 * len(x.offsets) }

func ReadRange[T int16 | int32](x *Index, start, end int) ([]T, error) {
	if x.stride <= 0 || start < 0 || start > end || end > x.samples {
		return nil, fmt.Errorf("invalid Rice range [%d:%d)", start, end)
	}
	if start == end {
		return []T{}, nil
	}
	first, last := start/x.stride, (end-1)/x.stride+1
	return decodePartitions[T](nil, x.payload[:x.offsets[last]], x.samples, start, end, x.stride, first, last, x.offsets[first])
}
