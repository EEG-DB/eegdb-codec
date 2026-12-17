package codec

import (
	"github.com/EEG-DB/eegdb-codec/internal/codec/lossy"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

func StepPhysFromUVPrecision(precisionUV float64, unit string) (float64, error) {
	return lossy.StepPhysFromUVPrecision(precisionUV, unit)
}
func QuantizeFloat32ToInt(samples []float32, step float64) (int, []int16, []int32, error) {
	return lossy.QuantizeFloat32ToInt(samples, step)
}
func QuantizeFloat64ToInt(samples []float64, step float64) (int, []int16, []int32, error) {
	return lossy.QuantizeFloat64ToInt(samples, step)
}
func IntegerizeFloat32Exact(samples []float32, step, offset float64) (int, []int16, []int32, error) {
	return lossy.IntegerizeFloat32Exact(samples, step, offset)
}
func IntegerizeFloat64Exact(samples []float64, step, offset float64) (int, []int16, []int32, error) {
	return lossy.IntegerizeFloat64Exact(samples, step, offset)
}
func IntegerizeFloat32Lossy(samples []float32, maxAbsError float64) (float64, float64, int, []int16, []int32, error) {
	return lossy.IntegerizeFloat32Lossy(samples, maxAbsError)
}
func IntegerizeFloat64Lossy(samples []float64, maxAbsError float64) (float64, float64, int, []int16, []int32, error) {
	return lossy.IntegerizeFloat64Lossy(samples, maxAbsError)
}
func EncodeFloat32IntegerizedExact(samples []float32, step, offset float64, codec BlockCodec, rate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	payload, algo, err := lossy.EncodeFloat32IntegerizedExact(samples, step, offset, internalBlockCodec(codec), rate, segmentDurationSec)
	return payload, wire.Algo(algo), err
}
func EncodeFloat64IntegerizedExact(samples []float64, step, offset float64, codec BlockCodec, rate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	payload, algo, err := lossy.EncodeFloat64IntegerizedExact(samples, step, offset, internalBlockCodec(codec), rate, segmentDurationSec)
	return payload, wire.Algo(algo), err
}
func EncodeFloat32IntegerizedLossy(samples []float32, maxAbsError float64, codec BlockCodec, rate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	payload, algo, err := lossy.EncodeFloat32IntegerizedLossy(samples, maxAbsError, internalBlockCodec(codec), rate, segmentDurationSec)
	return payload, wire.Algo(algo), err
}
func EncodeFloat64IntegerizedLossy(samples []float64, maxAbsError float64, codec BlockCodec, rate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	payload, algo, err := lossy.EncodeFloat64IntegerizedLossy(samples, maxAbsError, internalBlockCodec(codec), rate, segmentDurationSec)
	return payload, wire.Algo(algo), err
}
func EncodeFloat32Quantized(samples []float32, step float64, codec BlockCodec, rate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	payload, algo, err := lossy.EncodeFloat32Quantized(samples, step, internalBlockCodec(codec), rate, segmentDurationSec)
	return payload, wire.Algo(algo), err
}
func EncodeFloat64Quantized(samples []float64, step float64, codec BlockCodec, rate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	payload, algo, err := lossy.EncodeFloat64Quantized(samples, step, internalBlockCodec(codec), rate, segmentDurationSec)
	return payload, wire.Algo(algo), err
}
func DecodeFloat32Quantized(payload []byte, count int) ([]float32, error) {
	return lossy.DecodeFloat32Quantized(payload, count)
}
func DecodeFloat32QuantizedRange(payload []byte, count, start, end int) ([]float32, error) {
	return lossy.DecodeFloat32QuantizedRange(payload, count, start, end)
}
func DecodeFloat64QuantizedRange(payload []byte, count, start, end int) ([]float64, error) {
	return lossy.DecodeFloat64QuantizedRange(payload, count, start, end)
}
