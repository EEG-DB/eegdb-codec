package registry

import (
	"fmt"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// 各类型解码函数签名。Range 版支持只解 [start,end)，用于按时间窗读。
type (
	Int16RangeDecoder   func(payload []byte, numSamples, start, end int) ([]int16, error)
	Int32RangeDecoder   func(payload []byte, numSamples, start, end int) ([]int32, error)
	Float32RangeDecoder func(payload []byte, numSamples, start, end int) ([]float32, error)
	Float64RangeDecoder func(payload []byte, numSamples, start, end int) ([]float64, error)
	Int64Decoder        func(payload []byte, numSamples, start, end int) ([]int64, error)
	EventsDecoder       func(payload []byte, numEvents int) ([]wire.Event, error)
)

var (
	int16Decoders   map[wire.Algo]Int16RangeDecoder
	int32Decoders   map[wire.Algo]Int32RangeDecoder
	float32Decoders map[wire.Algo]Float32RangeDecoder
	float64Decoders map[wire.Algo]Float64RangeDecoder
	int64Decoders   map[wire.Algo]Int64Decoder
	eventsDecoders  map[wire.Algo]EventsDecoder
)

func registerInt16(algo wire.Algo, fn Int16RangeDecoder) {
	int16Decoders[algo] = fn
	registerCapability(wire.DataTypeADC_RAW_INT16, algo)
}

func registerInt32(algo wire.Algo, fn Int32RangeDecoder) {
	int32Decoders[algo] = fn
	registerCapability(wire.DataTypeADC_RAW_INT24, algo)
}

func registerFloat32(algo wire.Algo, fn Float32RangeDecoder) {
	float32Decoders[algo] = fn
	registerCapability(wire.DataTypeFLOAT32, algo)
}

func registerFloat64(algo wire.Algo, fn Float64RangeDecoder) {
	float64Decoders[algo] = fn
	registerCapability(wire.DataTypeFLOAT64, algo)
}

func registerInt64(algo wire.Algo, fn Int64Decoder) {
	int64Decoders[algo] = fn
	registerCapability(wire.DataTypeINT64, algo)
}

func registerEvents(algo wire.Algo, fn EventsDecoder) {
	eventsDecoders[algo] = fn
	registerCapability(wire.DataTypeEVENT, algo)
}

func DecodeInt16Range(algo wire.Algo, payload []byte, numSamples, start, end int) ([]int16, error) {
	fn, ok := int16Decoders[algo]
	if !ok {
		return nil, fmt.Errorf("unsupported int16 compression algo: %d", algo)
	}
	return decodeRange(fn, payload, numSamples, start, end)
}

func DecodeInt32Range(algo wire.Algo, payload []byte, numSamples, start, end int) ([]int32, error) {
	fn, ok := int32Decoders[algo]
	if !ok {
		return nil, fmt.Errorf("unsupported int32 compression algo: %d", algo)
	}
	return decodeRange(fn, payload, numSamples, start, end)
}

func DecodeFloat32(algo wire.Algo, payload []byte, numSamples int) ([]float32, error) {
	return DecodeFloat32Range(algo, payload, numSamples, 0, numSamples)
}

func DecodeFloat32Range(algo wire.Algo, payload []byte, numSamples, start, end int) ([]float32, error) {
	fn, ok := float32Decoders[algo]
	if !ok {
		return nil, fmt.Errorf("unsupported float32 compression algo: %d", algo)
	}
	return decodeRange(fn, payload, numSamples, start, end)
}

func DecodeFloat64(algo wire.Algo, payload []byte, numSamples int) ([]float64, error) {
	return DecodeFloat64Range(algo, payload, numSamples, 0, numSamples)
}

func DecodeFloat64Range(algo wire.Algo, payload []byte, numSamples, start, end int) ([]float64, error) {
	fn, ok := float64Decoders[algo]
	if !ok {
		return nil, fmt.Errorf("unsupported float64 compression algo: %d", algo)
	}
	return decodeRange(fn, payload, numSamples, start, end)
}

func DecodeInt64(algo wire.Algo, payload []byte, numSamples int) ([]int64, error) {
	return DecodeInt64Range(algo, payload, numSamples, 0, numSamples)
}

func DecodeInt64Range(algo wire.Algo, payload []byte, numSamples, start, end int) ([]int64, error) {
	fn, ok := int64Decoders[algo]
	if !ok {
		return nil, fmt.Errorf("unsupported int64 compression algo: %d", algo)
	}
	return decodeRange(fn, payload, numSamples, start, end)
}

func DecodeEvents(algo wire.Algo, payload []byte, numEvents int) ([]wire.Event, error) {
	if numEvents < 0 {
		return nil, fmt.Errorf("invalid event count %d", numEvents)
	}
	fn, ok := eventsDecoders[algo]
	if !ok {
		return nil, fmt.Errorf("unsupported event compression algo: %d", algo)
	}
	return fn(payload, numEvents)
}

// Ranges are half-open. Zero is never a sentinel for "all samples".
func decodeRange[T any](fn func([]byte, int, int, int) ([]T, error), payload []byte, n, start, end int) ([]T, error) {
	if start < 0 || start > end || end > n {
		return nil, fmt.Errorf("invalid sample range [%d,%d) for %d samples", start, end, n)
	}
	if start == end {
		return []T{}, nil
	}
	return fn(payload, n, start, end)
}
