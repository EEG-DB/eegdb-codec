package multichannel

func samplesToInt32(in []int16) []int32 {
	out := make([]int32, len(in))
	for i, value := range in {
		out[i] = int32(value)
	}
	return out
}
