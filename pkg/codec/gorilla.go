package codec

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/lossy"
	"github.com/eegdb/eegdb-codec/internal/codec/registry"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/gorilla"
	signalraw "github.com/eegdb/eegdb-codec/internal/codec/signal/raw"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// FloatEncodingOptions controls automatic affine integerization for a float
// chunk. Scale/Offset normally come from channel metadata. MaxAbsError enables
// lossy integerization when it is positive.
type FloatEncodingOptions struct {
	BlockCodec         BlockCodec
	SampleRate         float64
	SegmentDurationSec float64
	Scale              float64
	Offset             float64
	MaxAbsError        float64
}

// EncodeFloat32Samples 用 Gorilla XOR 压缩 float32，默认使用 Balanced 块压缩。
func EncodeFloat32Samples(samples []float32) (payload []byte, algo wire.Algo, err error) {
	return EncodeFloat32SamplesWithCodec(samples, BlockCodecBalanced)
}

// EncodeFloat32SamplesWithCodec：信号层 Gorilla → 可选 LZ4/Zstd 包裹。
func EncodeFloat32SamplesWithCodec(samples []float32, blockCodec BlockCodec) (payload []byte, algo wire.Algo, err error) {
	return EncodeFloat32SamplesAuto(samples, FloatEncodingOptions{BlockCodec: blockCodec, SegmentDurationSec: wire.DefaultSegmentDurationSec})
}

// EncodeFloat32SamplesAuto compares every valid affine integerization with the
// Gorilla/raw path and returns the smallest payload satisfying the options.
func EncodeFloat32SamplesAuto(samples []float32, options FloatEncodingOptions) (payload []byte, algo wire.Algo, err error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("empty float32 samples")
	}
	if options.SegmentDurationSec <= 0 {
		options.SegmentDurationSec = wire.DefaultSegmentDurationSec
	}
	candidates := make([]floatEncodingCandidate, 0, 3)
	if options.MaxAbsError > 0 {
		integerized, integerAlgo, integerErr := lossy.EncodeFloat32IntegerizedLossy(samples, options.MaxAbsError, internalBlockCodec(options.BlockCodec), options.SampleRate, options.SegmentDurationSec)
		if integerErr == nil {
			candidates = append(candidates, floatEncodingCandidate{payload: integerized, algo: wire.Algo(integerAlgo)})
		}
	} else if IsAdaptiveBlockCodec(options.BlockCodec) {
		for _, mapping := range exactFloatMappings(options.Scale, options.Offset) {
			integerized, integerAlgo, integerErr := lossy.EncodeFloat32IntegerizedExact(samples, mapping.step, mapping.offset, internalBlockCodec(options.BlockCodec), options.SampleRate, options.SegmentDurationSec)
			if integerErr == nil {
				candidates = append(candidates, floatEncodingCandidate{payload: integerized, algo: wire.Algo(integerAlgo)})
			}
		}
	}
	gorillaPayload, gorillaAlgo, gorillaErr := encodeFloat32Gorilla(samples, options.BlockCodec)
	if gorillaErr == nil {
		candidates = append(candidates, floatEncodingCandidate{payload: gorillaPayload, algo: gorillaAlgo})
	}
	return smallestFloatEncoding(candidates, gorillaErr)
}

func encodeFloat32Gorilla(samples []float32, blockCodec BlockCodec) (payload []byte, algo wire.Algo, err error) {
	inner, err := gorilla.CompressFloat32(samples)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoGorillaXOR, internalBlockCodec(blockCodec))
	if err == nil && IsAdaptiveBlockCodec(blockCodec) {
		raw := signalraw.EncodeFloat32(samples)
		if len(raw) < len(p) {
			return raw, wire.AlgoNone, nil
		}
	}
	return p, a, err
}

// DecodeFloat32Samples 按 algo 解压 float32（含块层 unwrap）。
func DecodeFloat32Samples(payload []byte, algo wire.Algo, numSamples int) ([]float32, error) {
	if algo == wire.AlgoUVQuantize {
		return lossy.DecodeFloat32Quantized(payload, numSamples)
	}
	return registry.DecodeFloat32(algo, payload, numSamples)
}

func DecodeFloat32SamplesRange(payload []byte, algo wire.Algo, numSamples, start, end int) ([]float32, error) {
	if algo == wire.AlgoUVQuantize {
		return lossy.DecodeFloat32QuantizedRange(payload, numSamples, start, end)
	}
	return registry.DecodeFloat32Range(algo, payload, numSamples, start, end)
}

// EncodeFloat64Samples 用 Gorilla XOR 压缩 float64，默认使用 Balanced 块压缩。
func EncodeFloat64Samples(samples []float64) (payload []byte, algo wire.Algo, err error) {
	return EncodeFloat64SamplesWithCodec(samples, BlockCodecBalanced)
}

// EncodeFloat64SamplesWithCodec：信号层 Gorilla → 可选 LZ4/Zstd 包裹。
func EncodeFloat64SamplesWithCodec(samples []float64, blockCodec BlockCodec) (payload []byte, algo wire.Algo, err error) {
	return EncodeFloat64SamplesAuto(samples, FloatEncodingOptions{BlockCodec: blockCodec, SegmentDurationSec: wire.DefaultSegmentDurationSec})
}

// EncodeFloat64SamplesAuto is the FLOAT64 counterpart of EncodeFloat32SamplesAuto.
func EncodeFloat64SamplesAuto(samples []float64, options FloatEncodingOptions) (payload []byte, algo wire.Algo, err error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("empty float64 samples")
	}
	if options.SegmentDurationSec <= 0 {
		options.SegmentDurationSec = wire.DefaultSegmentDurationSec
	}
	candidates := make([]floatEncodingCandidate, 0, 3)
	if options.MaxAbsError > 0 {
		integerized, integerAlgo, integerErr := lossy.EncodeFloat64IntegerizedLossy(samples, options.MaxAbsError, internalBlockCodec(options.BlockCodec), options.SampleRate, options.SegmentDurationSec)
		if integerErr == nil {
			candidates = append(candidates, floatEncodingCandidate{payload: integerized, algo: wire.Algo(integerAlgo)})
		}
	} else if IsAdaptiveBlockCodec(options.BlockCodec) {
		for _, mapping := range exactFloatMappings(options.Scale, options.Offset) {
			integerized, integerAlgo, integerErr := lossy.EncodeFloat64IntegerizedExact(samples, mapping.step, mapping.offset, internalBlockCodec(options.BlockCodec), options.SampleRate, options.SegmentDurationSec)
			if integerErr == nil {
				candidates = append(candidates, floatEncodingCandidate{payload: integerized, algo: wire.Algo(integerAlgo)})
			}
		}
	}
	gorillaPayload, gorillaAlgo, gorillaErr := encodeFloat64Gorilla(samples, options.BlockCodec)
	if gorillaErr == nil {
		candidates = append(candidates, floatEncodingCandidate{payload: gorillaPayload, algo: gorillaAlgo})
	}
	return smallestFloatEncoding(candidates, gorillaErr)
}

type floatEncodingCandidate struct {
	payload []byte
	algo    wire.Algo
}

func smallestFloatEncoding(candidates []floatEncodingCandidate, fallbackErr error) ([]byte, wire.Algo, error) {
	if len(candidates) == 0 {
		if fallbackErr != nil {
			return nil, 0, fallbackErr
		}
		return nil, 0, fmt.Errorf("no float compression candidate available")
	}
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if len(candidate.payload) < len(best.payload) {
			best = candidate
		}
	}
	return best.payload, best.algo, nil
}

func encodeFloat64Gorilla(samples []float64, blockCodec BlockCodec) (payload []byte, algo wire.Algo, err error) {
	inner, err := gorilla.CompressFloat64(samples)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoGorillaXOR, internalBlockCodec(blockCodec))
	if err == nil && IsAdaptiveBlockCodec(blockCodec) {
		raw := signalraw.EncodeFloat64(samples)
		if len(raw) < len(p) {
			return raw, wire.AlgoNone, nil
		}
	}
	return p, a, err
}

func DecodeFloat64Samples(payload []byte, algo wire.Algo, numSamples int) ([]float64, error) {
	if algo == wire.AlgoUVQuantize {
		return lossy.DecodeFloat64QuantizedRange(payload, numSamples, 0, numSamples)
	}
	return registry.DecodeFloat64(algo, payload, numSamples)
}

func DecodeFloat64SamplesRange(payload []byte, algo wire.Algo, numSamples, start, end int) ([]float64, error) {
	if algo == wire.AlgoUVQuantize {
		return lossy.DecodeFloat64QuantizedRange(payload, numSamples, start, end)
	}
	return registry.DecodeFloat64Range(algo, payload, numSamples, start, end)
}

type affineMapping struct{ step, offset float64 }

func exactFloatMappings(scale, offset float64) []affineMapping {
	mappings := make([]affineMapping, 0, 2)
	if scale > 0 && !math.IsNaN(scale) && !math.IsInf(scale, 0) && !math.IsNaN(offset) && !math.IsInf(offset, 0) {
		mappings = append(mappings, affineMapping{step: scale, offset: offset})
	}
	if scale != 1 || offset != 0 {
		mappings = append(mappings, affineMapping{step: 1})
	}
	return mappings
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
