package codec

import (
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/sharedhuffman"
	"github.com/eegdb/eegdb-codec/internal/codec/strategy"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// SharedHuffmanOptions explicitly enables shared models across frames in one
// self-contained PCM chunk. FrameSamples must be in [1,65536]; chunk length is
// limited to 1,048,576 samples. Chunks shorter than four frames use the baseline.
// Returned Algo and payload must be stored together. Old readers cannot decode
// AlgoSharedHuffman; deploy readers before enabling this opt-in writer path.
type SharedHuffmanOptions struct {
	FrameSamples       int
	SampleRate         float64
	SegmentDurationSec float64
	BlockCodec         BlockCodec
}

// SharedHuffmanModel is a validated, persistable difference model for a
// container-managed SHR1 payload. It is immutable and safe for concurrent use.
type SharedHuffmanModel struct {
	data   []byte
	bits   int
	parsed *sharedhuffman.ReusableModel
}

func TrainInt16SharedHuffmanModel(samples []int16, trainingSamples int) (*SharedHuffmanModel, error) {
	if trainingSamples > 0 && trainingSamples < len(samples) {
		samples = samples[:trainingSamples]
	}
	values := make([]int32, len(samples))
	for i, value := range samples {
		values[i] = int32(value)
	}
	data, err := sharedhuffman.TrainModel(values, 16, trainingSamples)
	if err != nil {
		return nil, err
	}
	return ParseSharedHuffmanModel(data, wire.DataTypeADC_RAW_INT16)
}

func TrainInt24SharedHuffmanModel(samples []int32, trainingSamples int) (*SharedHuffmanModel, error) {
	data, err := sharedhuffman.TrainModel(samples, 24, trainingSamples)
	if err != nil {
		return nil, err
	}
	return ParseSharedHuffmanModel(data, wire.DataTypeADC_RAW_INT24)
}

func ParseSharedHuffmanModel(data []byte, dataType wire.DataType) (*SharedHuffmanModel, error) {
	bits := sharedHuffmanBits(dataType)
	parsed, err := sharedhuffman.ParseReusableModel(data, bits)
	if err != nil {
		return nil, err
	}
	return &SharedHuffmanModel{data: append([]byte(nil), data...), bits: bits, parsed: parsed}, nil
}

func (m *SharedHuffmanModel) MarshalBinary() ([]byte, error) {
	if m == nil || (m.bits != 16 && m.bits != 24) {
		return nil, fmt.Errorf("invalid shared Huffman model")
	}
	return append([]byte(nil), m.data...), nil
}

func EncodeInt16SharedHuffmanReferenced(samples []int16, options SharedHuffmanOptions, model *SharedHuffmanModel, modelID uint32) ([]byte, error) {
	if model == nil || model.bits != 16 {
		return nil, fmt.Errorf("shared Huffman model type mismatch")
	}
	values := make([]int32, len(samples))
	for i, value := range samples {
		values[i] = int32(value)
	}
	return model.parsed.EncodeReferenced(values, options.FrameSamples, modelID)
}

func EncodeInt24SharedHuffmanReferenced(samples []int32, options SharedHuffmanOptions, model *SharedHuffmanModel, modelID uint32) ([]byte, error) {
	if model == nil || model.bits != 24 {
		return nil, fmt.Errorf("shared Huffman model type mismatch")
	}
	return model.parsed.EncodeReferenced(samples, options.FrameSamples, modelID)
}

// EncodeInt16SharedHuffman returns the smaller of a full SHF1 payload (model,
// directory and checksum included) and the ordinary codec policy's payload.
func EncodeInt16SharedHuffman(samples []int16, options SharedHuffmanOptions) ([]byte, wire.Algo, error) {
	return strategy.EncodeSharedHuffmanInt16(samples, options.FrameSamples, options.SampleRate, options.SegmentDurationSec, internalBlockCodec(options.BlockCodec))
}

func EncodeInt24SharedHuffman(samples []int32, options SharedHuffmanOptions) ([]byte, wire.Algo, error) {
	return strategy.EncodeSharedHuffmanInt24(samples, options.FrameSamples, options.SampleRate, options.SegmentDurationSec, internalBlockCodec(options.BlockCodec))
}

// SharedHuffmanReader owns an immutable copy of a validated SHF1 payload and
// caches its parsed model. Independent ReadRange calls are safe concurrently.
// Returned values use int32 for both INT16 and INT24; the standard DecodeInt16*
// and DecodeInt32* entrypoints also support AlgoSharedHuffman without this cache.
type SharedHuffmanReader struct{ decoder *sharedhuffman.Decoder }

func NewSharedHuffmanReader(payload []byte, dataType wire.DataType, numSamples int) (*SharedHuffmanReader, error) {
	bits := sharedHuffmanBits(dataType)
	// Validate before copying untrusted input so malformed large payloads cannot
	// induce an unnecessary allocation.
	if _, err := sharedhuffman.Open(payload, bits, numSamples); err != nil {
		return nil, err
	}
	owned := append([]byte(nil), payload...)
	decoder, err := sharedhuffman.Open(owned, bits, numSamples)
	if err != nil {
		return nil, err
	}
	return &SharedHuffmanReader{decoder}, nil
}

func NewReferencedSharedHuffmanReader(payload []byte, dataType wire.DataType, numSamples int, model *SharedHuffmanModel, modelID uint32) (*SharedHuffmanReader, error) {
	bits := sharedHuffmanBits(dataType)
	if model == nil || model.bits != bits {
		return nil, fmt.Errorf("shared Huffman model type mismatch")
	}
	owned := append([]byte(nil), payload...)
	parsed := model.parsed
	if parsed == nil {
		var err error
		parsed, err = sharedhuffman.ParseReusableModel(model.data, bits)
		if err != nil {
			return nil, err
		}
	}
	decoder, err := sharedhuffman.OpenReferencedWithModel(owned, bits, numSamples, parsed, modelID)
	if err != nil {
		return nil, err
	}
	return &SharedHuffmanReader{decoder}, nil
}

func ReferencedSharedHuffmanModelID(payload []byte) (uint32, error) {
	return sharedhuffman.ReferencedModelID(payload)
}

func sharedHuffmanBits(dataType wire.DataType) int {
	if dataType == wire.DataTypeADC_RAW_INT16 {
		return 16
	}
	if dataType == wire.DataTypeADC_RAW_INT24 {
		return 24
	}
	return 0
}

func (r *SharedHuffmanReader) ReadRange(start, end int) ([]int32, error) {
	return r.decoder.DecodeRange(start, end)
}
