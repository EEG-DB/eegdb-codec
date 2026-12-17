package strategy

import (
	"fmt"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/sharedhuffman"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// EncodeSharedHuffmanInt16 compares complete self-contained payloads. The
// baseline is the same ordinary codec policy used by the caller.
func EncodeSharedHuffmanInt16(samples []int16, frameSamples int, rate, segmentSeconds float64, mode block.BlockCodec) ([]byte, wire.Algo, error) {
	if !block.ValidBlockCodec(mode) {
		return nil, 0, fmt.Errorf("invalid shared Huffman baseline codec")
	}
	if len(samples) < 1 || len(samples) > sharedhuffman.MaxSamples || frameSamples < 1 || frameSamples > sharedhuffman.MaxFrameSamples {
		return nil, 0, fmt.Errorf("invalid shared Huffman input shape")
	}
	baseline, algo, err := EncodeInt16(samples, mode, rate, segmentSeconds)
	if err != nil {
		return nil, 0, err
	}
	if len(samples) < frameSamples*4 {
		return baseline, algo, nil
	}
	values := make([]int32, len(samples))
	for i, v := range samples {
		values[i] = int32(v)
	}
	encoded, err := sharedhuffman.Encode(values, 16, frameSamples)
	if err == nil && len(encoded) < len(baseline) {
		return encoded, wire.AlgoSharedHuffman, nil
	}
	return baseline, algo, nil
}

func EncodeSharedHuffmanInt24(samples []int32, frameSamples int, rate, segmentSeconds float64, mode block.BlockCodec) ([]byte, wire.Algo, error) {
	if !block.ValidBlockCodec(mode) {
		return nil, 0, fmt.Errorf("invalid shared Huffman baseline codec")
	}
	if len(samples) < 1 || len(samples) > sharedhuffman.MaxSamples || frameSamples < 1 || frameSamples > sharedhuffman.MaxFrameSamples {
		return nil, 0, fmt.Errorf("invalid shared Huffman input shape")
	}
	baseline, algo, err := EncodeInt32(samples, mode, rate, segmentSeconds)
	if err != nil {
		return nil, 0, err
	}
	if len(samples) < frameSamples*4 {
		return baseline, algo, nil
	}
	encoded, err := sharedhuffman.Encode(samples, 24, frameSamples)
	if err == nil && len(encoded) < len(baseline) {
		return encoded, wire.AlgoSharedHuffman, nil
	}
	return baseline, algo, nil
}
