package codec

import (
	"github.com/eegdb/eegdb-codec/internal/codec/registry"
	"github.com/eegdb/eegdb-codec/internal/codec/strategy"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// EncodeInt16Samples compresses int16 samples with Delta+BitPack + block codec (default: best).
func EncodeInt16Samples(samples []int16) (payload []byte, algo uint8, err error) {
	return EncodeInt16SamplesWithCodec(samples, BlockCodecBest, 0)
}

// EncodeInt16SamplesWithCodec compresses int16 samples (DESIGN 搂5.4 0x01/0x10/0x11/0x12/0x13).
// sampleRate selects the segment window (segment_duration_sec 脳 rate); 0 uses fallback segment size.
func EncodeInt16SamplesWithCodec(samples []int16, blockCodec BlockCodec, sampleRate float64) (payload []byte, algo uint8, err error) {
	p, a, err := strategy.EncodeInt16(samples, blockCodec, sampleRate)
	return p, uint8(a), err
}

// DecodeInt16Samples decompresses int16 chunk payload for the given algorithm code.
func DecodeInt16Samples(payload []byte, algo uint8, numSamples int) ([]int16, error) {
	return DecodeInt16SamplesRange(payload, algo, numSamples, 0, numSamples)
}

// DecodeInt16SamplesRange decompresses samples[start:end) from a chunk of numSamples total.
func DecodeInt16SamplesRange(payload []byte, algo uint8, numSamples, start, end int) ([]int16, error) {
	return registry.DecodeInt16Range(wire.Algo(algo), payload, numSamples, start, end)
}

// EncodeInt32Samples compresses int32 samples (INT24 wire) with Delta+BitPack + block codec.
func EncodeInt32Samples(samples []int32) (payload []byte, algo uint8, err error) {
	return EncodeInt32SamplesWithCodec(samples, BlockCodecBest, 0)
}

// EncodeInt32SamplesWithCodec compresses int32 samples for INT24 storage.
func EncodeInt32SamplesWithCodec(samples []int32, blockCodec BlockCodec, sampleRate float64) (payload []byte, algo uint8, err error) {
	p, a, err := strategy.EncodeInt32(samples, blockCodec, sampleRate)
	return p, uint8(a), err
}

// DecodeInt32Samples decompresses int32 chunk payload for the given algorithm code.
func DecodeInt32Samples(payload []byte, algo uint8, numSamples int) ([]int32, error) {
	return DecodeInt32SamplesRange(payload, algo, numSamples, 0, numSamples)
}

// DecodeInt32SamplesRange decompresses samples[start:end) from a chunk of numSamples total.
func DecodeInt32SamplesRange(payload []byte, algo uint8, numSamples, start, end int) ([]int32, error) {
	return registry.DecodeInt32Range(wire.Algo(algo), payload, numSamples, start, end)
}
