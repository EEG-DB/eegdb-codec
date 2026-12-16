package multichannel

// pcmRow borrows INT24 input directly and widens INT16 into caller scratch.
func pcmRow[T int16 | int32](in []T, scratch []int32) []int32 {
	if row, ok := any(in).([]int32); ok {
		return row
	}
	out := scratch[:len(in)]
	for i, value := range in {
		out[i] = int32(value)
	}
	return out
}
