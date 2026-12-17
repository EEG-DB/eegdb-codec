package codec

import "github.com/EEG-DB/eegdb-codec/internal/codec/signal/columnar"

// ColumnarOptions enables offline byte/bit-plane trials with bounded range reads.
// FrameSamples must be 1..2048. The returned payload uses wire.AlgoColumnar.
// Discrete run/dictionary candidates are also compared by exact encoded size.
type ColumnarOptions struct {
	FrameSamples int
	BitPlanes    bool
}

func EncodeInt16Columnar(samples []int16, options ColumnarOptions) ([]byte, error) {
	return columnar.Encode(samples, 16, options.FrameSamples, options.BitPlanes)
}
func EncodeInt24Columnar(samples []int32, options ColumnarOptions) ([]byte, error) {
	return columnar.Encode(samples, 24, options.FrameSamples, options.BitPlanes)
}
