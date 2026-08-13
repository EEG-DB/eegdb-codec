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

// EncodeFloat32Samples 用 Gorilla XOR 压缩 float32，默认再套 Best 块压缩。
func EncodeFloat32Samples(samples []float32) (payload []byte, algo uint8, err error) {
	return EncodeFloat32SamplesWithCodec(samples, BlockCodecBest)
}

// EncodeFloat32SamplesWithCodec：信号层 Gorilla → 可选 LZ4/Zstd 包裹。
func EncodeFloat32SamplesWithCodec(samples []float32, blockCodec BlockCodec) (payload []byte, algo uint8, err error) {
	inner, err := gorilla.CompressFloat32(samples)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoGorillaXOR, blockCodec)
	if err != nil {
		return nil, 0, err
	}
	if blockCodec == BlockCodecBest {
		raw := encodeRawFloat32(samples)
		if len(raw) < len(p) {
			return raw, uint8(wire.AlgoNone), nil
		}
	}
	return p, uint8(a), nil
}

// DecodeFloat32Samples 按 algo 解压 float32（含块层 unwrap）。
func DecodeFloat32Samples(payload []byte, algo uint8, numSamples int) ([]float32, error) {
	if wire.Algo(algo) == wire.AlgoNone {
		return DecodeFloat32Raw(payload, numSamples)
	}
	return registry.DecodeFloat32(wire.Algo(algo), payload, numSamples)
}

// EncodeFloat64Samples 用 Gorilla XOR 压缩 float64，默认 Best 块压缩。
func EncodeFloat64Samples(samples []float64) (payload []byte, algo uint8, err error) {
	return EncodeFloat64SamplesWithCodec(samples, BlockCodecBest)
}

// EncodeFloat64SamplesWithCodec：信号层 Gorilla → 可选 LZ4/Zstd 包裹。
func EncodeFloat64SamplesWithCodec(samples []float64, blockCodec BlockCodec) (payload []byte, algo uint8, err error) {
	inner, err := gorilla.CompressFloat64(samples)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoGorillaXOR, blockCodec)
	if err != nil {
		return nil, 0, err
	}
	if blockCodec == BlockCodecBest {
		raw := encodeRawFloat64(samples)
		if len(raw) < len(p) {
			return raw, uint8(wire.AlgoNone), nil
		}
	}
	return p, uint8(a), nil
}

func DecodeFloat64Samples(payload []byte, algo uint8, numSamples int) ([]float64, error) {
	if wire.Algo(algo) == wire.AlgoNone {
		return decodeRawFloat64(payload, numSamples)
	}
	return registry.DecodeFloat64(wire.Algo(algo), payload, numSamples)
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
