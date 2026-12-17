package codec

import "github.com/EEG-DB/eegdb-codec/internal/codec/signal/framebp"

func FrameBitPackCompressInt32(samples []int32) ([]byte, error) {
	return framebp.FrameBitPackCompressInt32(samples)
}
func FrameBitPackDecompressInt32(data []byte, numSamples int) ([]int32, error) {
	return framebp.FrameBitPackDecompressInt32(data, numSamples)
}
func FrameBitPackDecompressInt32Range(data []byte, numSamples, start, end int) ([]int32, error) {
	return framebp.FrameBitPackDecompressInt32Range(data, numSamples, start, end)
}
