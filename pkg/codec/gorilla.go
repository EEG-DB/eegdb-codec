package codec

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/registry"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/gorilla"
	signalraw "github.com/eegdb/eegdb-codec/internal/codec/signal/raw"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// EncodeFloat32Samples 用 Gorilla XOR 压缩 float32，默认再套 Best 块压缩。
func EncodeFloat32Samples(samples []float32) (payload []byte, algo wire.Algo, err error) {
	return EncodeFloat32SamplesWithCodec(samples, BlockCodecBest)
}

// EncodeFloat32SamplesWithCodec：信号层 Gorilla → 可选 LZ4/Zstd 包裹。
func EncodeFloat32SamplesWithCodec(samples []float32, blockCodec BlockCodec) (payload []byte, algo wire.Algo, err error) {
	inner, err := gorilla.CompressFloat32(samples)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoGorillaXOR, internalBlockCodec(blockCodec))
	if err == nil && blockCodec == BlockCodecBest {
		raw := signalraw.EncodeFloat32(samples)
		if len(raw) < len(p) {
			return raw, wire.AlgoNone, nil
		}
	}
	return p, a, err
}

// DecodeFloat32Samples 按 algo 解压 float32（含块层 unwrap）。
func DecodeFloat32Samples(payload []byte, algo wire.Algo, numSamples int) ([]float32, error) {
	return registry.DecodeFloat32(algo, payload, numSamples)
}

func DecodeFloat32SamplesRange(payload []byte, algo wire.Algo, numSamples, start, end int) ([]float32, error) {
	return registry.DecodeFloat32Range(algo, payload, numSamples, start, end)
}

// EncodeFloat64Samples 用 Gorilla XOR 压缩 float64，默认 Best 块压缩。
func EncodeFloat64Samples(samples []float64) (payload []byte, algo wire.Algo, err error) {
	return EncodeFloat64SamplesWithCodec(samples, BlockCodecBest)
}

// EncodeFloat64SamplesWithCodec：信号层 Gorilla → 可选 LZ4/Zstd 包裹。
func EncodeFloat64SamplesWithCodec(samples []float64, blockCodec BlockCodec) (payload []byte, algo wire.Algo, err error) {
	inner, err := gorilla.CompressFloat64(samples)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoGorillaXOR, internalBlockCodec(blockCodec))
	if err == nil && blockCodec == BlockCodecBest {
		raw := signalraw.EncodeFloat64(samples)
		if len(raw) < len(p) {
			return raw, wire.AlgoNone, nil
		}
	}
	return p, a, err
}

func DecodeFloat64Samples(payload []byte, algo wire.Algo, numSamples int) ([]float64, error) {
	return registry.DecodeFloat64(algo, payload, numSamples)
}

func DecodeFloat64SamplesRange(payload []byte, algo wire.Algo, numSamples, start, end int) ([]float64, error) {
	return registry.DecodeFloat64Range(algo, payload, numSamples, start, end)
}

// DecodeFloat32Raw 将未压缩的小端 float32 字节流还原为采样（algo=None 路径）。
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
