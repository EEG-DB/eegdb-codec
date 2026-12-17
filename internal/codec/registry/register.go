package registry

import (
	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/flac"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/wavpack"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/adaptivepcm"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/columnar"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	sigevents "github.com/EEG-DB/eegdb-codec/internal/codec/signal/events"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/framebp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/gorilla"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rans"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/raw"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/sharedhuffman"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/simple8b"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// init 填充解码路由表：algo → 具体 Decode 函数。
// Decoder registration also populates the public capability matrix.
func init() {
	// 解码入口的调用链是：
	// pkg/codec.Decode* -> registry.Decode* -> 这里注册的具体 decoder。
	// 新增算法时，需要把 wire.Algo 和实现函数登记在对应类型的 map 里。
	int16Decoders = make(map[wire.Algo]Int16RangeDecoder)
	int32Decoders = make(map[wire.Algo]Int32RangeDecoder)
	float32Decoders = make(map[wire.Algo]Float32RangeDecoder)
	float64Decoders = make(map[wire.Algo]Float64RangeDecoder)
	int64Decoders = make(map[wire.Algo]Int64Decoder)
	eventsDecoders = make(map[wire.Algo]EventsDecoder)
	capabilities = make(map[capabilityKey]struct{})

	registerCapability(wire.DataTypeADC_RAW_INT16, wire.AlgoNone, wire.AlgoDWTLossy, wire.AlgoDCTLossy)
	registerCapability(wire.DataTypeADC_RAW_INT24, wire.AlgoNone, wire.AlgoDWTLossy, wire.AlgoDCTLossy)
	registerCapability(wire.DataTypeFLOAT32, wire.AlgoNone, wire.AlgoUVQuantize)
	registerCapability(wire.DataTypeFLOAT64, wire.AlgoNone, wire.AlgoUVQuantize)
	registerCapability(wire.DataTypeINT64, wire.AlgoNone)

	registerInt16(wire.AlgoRANS, rans.DecodeRange[int16])
	registerInt16(wire.AlgoColumnar, columnar.Decode16)
	registerInt16(wire.AlgoDeltaBitPack, deltabp.DecodeSegmentedInt16Range)
	registerInt16(wire.AlgoNone, raw.DecodeInt16Range)
	registerInt16(wire.AlgoPredictiveRice, rice.DecodePredictiveRiceInt16Range)
	registerInt16(wire.AlgoAdaptivePCM, adaptivepcm.DecodeInt16Range)
	registerInt16(wire.AlgoLPCRice, lpcrice.DecodeInt16Range)
	registerInt16(wire.AlgoSharedHuffman, sharedhuffman.DecodeInt16Range)
	registerInt16(wire.AlgoLZ4, func(payload []byte, numSamples, start, end int) ([]int16, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoLZ4, block.DeltaLimit(numSamples, true))
		if err != nil {
			return nil, err
		}
		return DecodeInt16Range(innerAlgo, inner, numSamples, start, end)
	})
	registerInt16(wire.AlgoZstd, func(payload []byte, numSamples, start, end int) ([]int16, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoZstd, block.DeltaLimit(numSamples, true))
		if err != nil {
			return nil, err
		}
		return DecodeInt16Range(innerAlgo, inner, numSamples, start, end)
	})
	registerInt16(wire.AlgoFLAC, flac.DecodeInt16Range)
	registerInt16(wire.AlgoWavPack, wavpack.DecodeInt16Range)

	registerInt32(wire.AlgoRANS, rans.DecodeRange[int32])
	registerInt32(wire.AlgoColumnar, columnar.Decode24)
	registerInt32(wire.AlgoDeltaBitPack, deltabp.DecodeSegmentedInt32Range)
	registerInt32(wire.AlgoNone, raw.DecodeInt24Range)
	registerInt32(wire.AlgoPredictiveRice, rice.DecodePredictiveRiceInt32Range)
	registerInt32(wire.AlgoFrameBitPack, framebp.FrameBitPackDecompressInt32Range)
	registerInt32(wire.AlgoAdaptivePCM, adaptivepcm.DecodeInt32Range)
	registerInt32(wire.AlgoLPCRice, lpcrice.DecodeInt32Range)
	registerInt32(wire.AlgoSharedHuffman, sharedhuffman.DecodeInt24Range)
	registerInt32(wire.AlgoLZ4, func(payload []byte, numSamples, start, end int) ([]int32, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoLZ4, block.DeltaLimit(numSamples, false))
		if err != nil {
			return nil, err
		}
		return DecodeInt32Range(innerAlgo, inner, numSamples, start, end)
	})
	registerInt32(wire.AlgoZstd, func(payload []byte, numSamples, start, end int) ([]int32, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoZstd, block.DeltaLimit(numSamples, false))
		if err != nil {
			return nil, err
		}
		return DecodeInt32Range(innerAlgo, inner, numSamples, start, end)
	})
	registerInt32(wire.AlgoFLAC, flac.DecodeInt24Range)
	registerInt32(wire.AlgoWavPack, func(payload []byte, numSamples, start, end int) ([]int32, error) {
		raw, _, _, err := wavpack.DecodeRange(payload, numSamples, start, end)
		return raw, err
	})

	registerFloat32(wire.AlgoGorillaXOR, gorilla.DecompressFloat32Range)
	registerFloat32(wire.AlgoNone, raw.DecodeFloat32Range)
	registerFloat32(wire.AlgoLZ4, func(payload []byte, numSamples, start, end int) ([]float32, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoLZ4, block.DecodeLimit(numSamples, 8))
		if err != nil {
			return nil, err
		}
		return DecodeFloat32Range(innerAlgo, inner, numSamples, start, end)
	})
	registerFloat32(wire.AlgoZstd, func(payload []byte, numSamples, start, end int) ([]float32, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoZstd, block.DecodeLimit(numSamples, 8))
		if err != nil {
			return nil, err
		}
		return DecodeFloat32Range(innerAlgo, inner, numSamples, start, end)
	})

	registerFloat64(wire.AlgoGorillaXOR, gorilla.DecompressFloat64Range)
	registerFloat64(wire.AlgoNone, raw.DecodeFloat64Range)
	registerFloat64(wire.AlgoLZ4, func(payload []byte, numSamples, start, end int) ([]float64, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoLZ4, block.DecodeLimit(numSamples, 16))
		if err != nil {
			return nil, err
		}
		return DecodeFloat64Range(innerAlgo, inner, numSamples, start, end)
	})
	registerFloat64(wire.AlgoZstd, func(payload []byte, numSamples, start, end int) ([]float64, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoZstd, block.DecodeLimit(numSamples, 16))
		if err != nil {
			return nil, err
		}
		return DecodeFloat64Range(innerAlgo, inner, numSamples, start, end)
	})

	registerInt64(wire.AlgoDeltaOfDeltaS8b, simple8b.DecompressRange)
	registerInt64(wire.AlgoNone, simple8b.DecodeRawRange)
	registerInt64(wire.AlgoLZ4, func(payload []byte, numSamples, start, end int) ([]int64, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoLZ4, block.DecodeLimit(numSamples, 12))
		if err != nil {
			return nil, err
		}
		return DecodeInt64Range(innerAlgo, inner, numSamples, start, end)
	})
	registerInt64(wire.AlgoZstd, func(payload []byte, numSamples, start, end int) ([]int64, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoZstd, block.DecodeLimit(numSamples, 12))
		if err != nil {
			return nil, err
		}
		return DecodeInt64Range(innerAlgo, inner, numSamples, start, end)
	})

	registerEvents(wire.AlgoRLE, sigevents.DecodeDict)
	registerEvents(wire.AlgoLZ4, func(payload []byte, numEvents int) ([]wire.Event, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoLZ4, block.MaxInnerSize)
		if err != nil {
			return nil, err
		}
		return DecodeEvents(innerAlgo, inner, numEvents)
	})
	registerEvents(wire.AlgoZstd, func(payload []byte, numEvents int) ([]wire.Event, error) {
		inner, innerAlgo, err := block.Unwrap(payload, wire.AlgoZstd, block.MaxInnerSize)
		if err != nil {
			return nil, err
		}
		return DecodeEvents(innerAlgo, inner, numEvents)
	})
	registerEvents(wire.AlgoNone, sigevents.DecodeRaw)
}
