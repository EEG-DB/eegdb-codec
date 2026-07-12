package codec

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/registry"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/gorilla"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

func EncodeFloat32Samples(samples []float32) (payload []byte, algo uint8, err error) {
	return EncodeFloat32SamplesWithCodec(samples, BlockCodecBest)
}

func EncodeFloat32SamplesWithCodec(samples []float32, blockCodec BlockCodec) (payload []byte, algo uint8, err error) {
	inner, err := gorilla.CompressFloat32(samples)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoGorillaXOR, blockCodec)
	return p, uint8(a), err
}

func DecodeFloat32Samples(payload []byte, algo uint8, numSamples int) ([]float32, error) {
	return registry.DecodeFloat32(wire.Algo(algo), payload, numSamples)
}

func EncodeFloat64Samples(samples []float64) (payload []byte, algo uint8, err error) {
	return EncodeFloat64SamplesWithCodec(samples, BlockCodecBest)
}

func EncodeFloat64SamplesWithCodec(samples []float64, blockCodec BlockCodec) (payload []byte, algo uint8, err error) {
	inner, err := gorilla.CompressFloat64(samples)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoGorillaXOR, blockCodec)
	return p, uint8(a), err
}

func DecodeFloat64Samples(payload []byte, algo uint8, numSamples int) ([]float64, error) {
	return registry.DecodeFloat64(wire.Algo(algo), payload, numSamples)
}

func DecodeFloat32Raw(data []byte, n int) ([]float32, error) {
	if len(data) != n*4 {
		return nil, fmt.Errorf("float32 raw size mismatch")
	}
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return out, nil
}
