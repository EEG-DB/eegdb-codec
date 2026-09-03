package lossy

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/registry"
	"github.com/eegdb/eegdb-codec/internal/codec/strategy"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

const (
	uvqMagicV1      = "UVQ1"
	uvqMagicV2      = "UVQ2"
	uvqHeaderSizeV1 = 4 + 8 + 1 + 1 + 4 // magic + step + bits + innerAlgo + innerLen
	uvqHeaderSizeV2 = 4 + 8 + 8 + 1 + 1 + 1 + 1 + 4
	uvqBitsInt16    = 1
	uvqBitsInt24    = 2
	uvqFlagExact    = 1
	uvqInt24Min     = -8388608
	uvqInt24Max     = 8388607
)

// StepPhysFromUVPrecision 把「微伏精度」换算成采样物理单位下的量化步长。
// unit 为 ""/"uV" 时直接用 precisionUV；其他受支持单位按伏特比例换算。
func StepPhysFromUVPrecision(precisionUV float64, unit string) (float64, error) {
	if precisionUV <= 0 || math.IsNaN(precisionUV) || math.IsInf(precisionUV, 0) {
		return 0, fmt.Errorf("uvq: invalid precision_uv %v", precisionUV)
	}
	u := strings.ToLower(strings.TrimSpace(unit))
	u = strings.ReplaceAll(u, "\u00b5", "u")
	u = strings.ReplaceAll(u, "\u03bc", "u")
	switch u {
	case "", "uv":
		return precisionUV, nil
	case "nv":
		return precisionUV * 1e3, nil
	case "mv":
		return precisionUV * 1e-3, nil
	case "v":
		return precisionUV * 1e-6, nil
	default:
		return 0, fmt.Errorf("uvq: unsupported physical unit %q", unit)
	}
}

// QuantizeFloat32ToInt 按固定步长量化，并自动选 INT16 或 INT24 宿主表示。
func QuantizeFloat32ToInt(samples []float32, stepPhys float64) (bits int, i16 []int16, i32 []int32, err error) {
	if stepPhys <= 0 || math.IsNaN(stepPhys) || math.IsInf(stepPhys, 0) {
		return 0, nil, nil, fmt.Errorf("uvq: invalid step %v", stepPhys)
	}
	if len(samples) == 0 {
		return 16, nil, nil, nil
	}
	q := make([]int32, len(samples))
	fitsInt16 := true
	for i, v := range samples {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return 0, nil, nil, fmt.Errorf("uvq: non-finite sample at %d", i)
		}
		quantized := math.Round(float64(v) / stepPhys)
		if quantized < uvqInt24Min || quantized > uvqInt24Max {
			return 0, nil, nil, fmt.Errorf("uvq: sample at %d exceeds int24 quantization range", i)
		}
		q[i] = int32(quantized)
		if q[i] < -32768 || q[i] > 32767 {
			fitsInt16 = false
		}
	}
	if fitsInt16 {
		out := make([]int16, len(q))
		for i, value := range q {
			out[i] = int16(value)
		}
		return 16, out, nil, nil
	}
	return 24, nil, q, nil
}

// QuantizeFloat64ToInt is the FLOAT64 counterpart of QuantizeFloat32ToInt.
func QuantizeFloat64ToInt(samples []float64, stepPhys float64) (bits int, i16 []int16, i32 []int32, err error) {
	if stepPhys <= 0 || math.IsNaN(stepPhys) || math.IsInf(stepPhys, 0) {
		return 0, nil, nil, fmt.Errorf("uvq: invalid step %v", stepPhys)
	}
	if len(samples) == 0 {
		return 16, nil, nil, nil
	}
	quantized := make([]int32, len(samples))
	fitsInt16 := true
	for i, value := range samples {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, nil, nil, fmt.Errorf("uvq: non-finite sample at %d", i)
		}
		q := math.Round(value / stepPhys)
		if q < uvqInt24Min || q > uvqInt24Max {
			return 0, nil, nil, fmt.Errorf("uvq: sample at %d exceeds int24 quantization range", i)
		}
		quantized[i] = int32(q)
		if quantized[i] < -32768 || quantized[i] > 32767 {
			fitsInt16 = false
		}
	}
	if fitsInt16 {
		out := make([]int16, len(quantized))
		for i, value := range quantized {
			out[i] = int16(value)
		}
		return 16, out, nil, nil
	}
	return 24, nil, quantized, nil
}

// IntegerizeFloat32Exact maps samples to affine integers and accepts the
// mapping only when decoding offset+integer*step reproduces every float bit.
func IntegerizeFloat32Exact(samples []float32, step, offset float64) (bits int, i16 []int16, i32 []int32, err error) {
	if !validAffineParameters(step, offset) {
		return 0, nil, nil, fmt.Errorf("uvq: invalid exact affine mapping step=%v offset=%v", step, offset)
	}
	values := make([]int32, len(samples))
	fitsInt16 := true
	for index, sample := range samples {
		if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) {
			return 0, nil, nil, fmt.Errorf("uvq: non-finite sample at %d", index)
		}
		integer := math.Round((float64(sample) - offset) / step)
		if integer < uvqInt24Min || integer > uvqInt24Max {
			return 0, nil, nil, fmt.Errorf("uvq: exact integer at %d exceeds int24 range", index)
		}
		reconstructed := float32(offset + integer*step)
		if math.Float32bits(reconstructed) != math.Float32bits(sample) {
			return 0, nil, nil, fmt.Errorf("uvq: affine mapping is not exact at sample %d", index)
		}
		values[index] = int32(integer)
		if integer < -32768 || integer > 32767 {
			fitsInt16 = false
		}
	}
	return narrowIntegerized(values, fitsInt16)
}

// IntegerizeFloat64Exact is the FLOAT64 counterpart of IntegerizeFloat32Exact.
func IntegerizeFloat64Exact(samples []float64, step, offset float64) (bits int, i16 []int16, i32 []int32, err error) {
	if !validAffineParameters(step, offset) {
		return 0, nil, nil, fmt.Errorf("uvq: invalid exact affine mapping step=%v offset=%v", step, offset)
	}
	values := make([]int32, len(samples))
	fitsInt16 := true
	for index, sample := range samples {
		if math.IsNaN(sample) || math.IsInf(sample, 0) {
			return 0, nil, nil, fmt.Errorf("uvq: non-finite sample at %d", index)
		}
		integer := math.Round((sample - offset) / step)
		if integer < uvqInt24Min || integer > uvqInt24Max {
			return 0, nil, nil, fmt.Errorf("uvq: exact integer at %d exceeds int24 range", index)
		}
		reconstructed := offset + integer*step
		if math.Float64bits(reconstructed) != math.Float64bits(sample) {
			return 0, nil, nil, fmt.Errorf("uvq: affine mapping is not exact at sample %d", index)
		}
		values[index] = int32(integer)
		if integer < -32768 || integer > 32767 {
			fitsInt16 = false
		}
	}
	return narrowIntegerized(values, fitsInt16)
}

func validAffineParameters(step, offset float64) bool {
	return step > 0 && !math.IsNaN(step) && !math.IsInf(step, 0) && !math.IsNaN(offset) && !math.IsInf(offset, 0)
}

func narrowIntegerized(values []int32, fitsInt16 bool) (int, []int16, []int32, error) {
	if fitsInt16 {
		out := make([]int16, len(values))
		for index, value := range values {
			out[index] = int16(value)
		}
		return 16, out, nil, nil
	}
	return 24, nil, values, nil
}

// IntegerizeFloat32Lossy chooses the largest affine quantization step whose
// reconstructed FLOAT32 values satisfy maxAbsError, then selects INT16/INT24.
func IntegerizeFloat32Lossy(samples []float32, maxAbsError float64) (step, offset float64, bits int, i16 []int16, i32 []int32, err error) {
	values := make([]float64, len(samples))
	for index, sample := range samples {
		values[index] = float64(sample)
	}
	step, offset, integers, fitsInt16, err := integerizeLossy(values, maxAbsError, func(value float64) float64 {
		return float64(float32(value))
	})
	if err != nil {
		return 0, 0, 0, nil, nil, err
	}
	bits, i16, i32, err = narrowIntegerized(integers, fitsInt16)
	return step, offset, bits, i16, i32, err
}

// IntegerizeFloat64Lossy is the FLOAT64 counterpart of IntegerizeFloat32Lossy.
func IntegerizeFloat64Lossy(samples []float64, maxAbsError float64) (step, offset float64, bits int, i16 []int16, i32 []int32, err error) {
	step, offset, integers, fitsInt16, err := integerizeLossy(samples, maxAbsError, func(value float64) float64 { return value })
	if err != nil {
		return 0, 0, 0, nil, nil, err
	}
	bits, i16, i32, err = narrowIntegerized(integers, fitsInt16)
	return step, offset, bits, i16, i32, err
}

func integerizeLossy(samples []float64, maxAbsError float64, storedPrecision func(float64) float64) (float64, float64, []int32, bool, error) {
	if len(samples) == 0 {
		return 0, 0, nil, false, fmt.Errorf("uvq: empty samples")
	}
	if maxAbsError <= 0 || math.IsNaN(maxAbsError) || math.IsInf(maxAbsError, 0) {
		return 0, 0, nil, false, fmt.Errorf("uvq: invalid maximum absolute error %v", maxAbsError)
	}
	minimum, maximum := samples[0], samples[0]
	for index, sample := range samples {
		if math.IsNaN(sample) || math.IsInf(sample, 0) {
			return 0, 0, nil, false, fmt.Errorf("uvq: non-finite sample at %d", index)
		}
		if sample < minimum {
			minimum = sample
		}
		if sample > maximum {
			maximum = sample
		}
	}
	offset := storedPrecision(minimum/2 + maximum/2)
	for _, step := range []float64{math.Nextafter(2*maxAbsError, 0), maxAbsError} {
		if step <= 0 || math.IsInf(step, 0) {
			continue
		}
		integers := make([]int32, len(samples))
		fitsInt16, valid := true, true
		for index, sample := range samples {
			integer := math.Round((sample - offset) / step)
			if integer < uvqInt24Min || integer > uvqInt24Max {
				valid = false
				break
			}
			reconstructed := storedPrecision(offset + integer*step)
			if math.Abs(reconstructed-sample) > maxAbsError {
				valid = false
				break
			}
			integers[index] = int32(integer)
			if integer < -32768 || integer > 32767 {
				fitsInt16 = false
			}
		}
		if valid {
			return step, offset, integers, fitsInt16, nil
		}
	}
	return 0, 0, nil, false, fmt.Errorf("uvq: samples cannot be integerized within maximum absolute error %v and int24 range", maxAbsError)
}

func EncodeFloat32IntegerizedExact(samples []float32, step, offset float64, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("uvq: empty samples")
	}
	bits, i16, i32, err := IntegerizeFloat32Exact(samples, step, offset)
	if err != nil {
		return nil, 0, err
	}
	return encodeIntegerizedInts(bits, i16, i32, step, offset, uvqFlagExact, blockCodec, sampleRate, segmentDurationSec)
}

func EncodeFloat64IntegerizedExact(samples []float64, step, offset float64, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("uvq: empty samples")
	}
	bits, i16, i32, err := IntegerizeFloat64Exact(samples, step, offset)
	if err != nil {
		return nil, 0, err
	}
	return encodeIntegerizedInts(bits, i16, i32, step, offset, uvqFlagExact, blockCodec, sampleRate, segmentDurationSec)
}

func EncodeFloat32IntegerizedLossy(samples []float32, maxAbsError float64, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, uint8, error) {
	step, offset, bits, i16, i32, err := IntegerizeFloat32Lossy(samples, maxAbsError)
	if err != nil {
		return nil, 0, err
	}
	return encodeIntegerizedInts(bits, i16, i32, step, offset, 0, blockCodec, sampleRate, segmentDurationSec)
}

func EncodeFloat64IntegerizedLossy(samples []float64, maxAbsError float64, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, uint8, error) {
	step, offset, bits, i16, i32, err := IntegerizeFloat64Lossy(samples, maxAbsError)
	if err != nil {
		return nil, 0, err
	}
	return encodeIntegerizedInts(bits, i16, i32, step, offset, 0, blockCodec, sampleRate, segmentDurationSec)
}

// EncodeFloat32Quantized lossily compresses float32 by fixed-step quantize to int16/int24 PCM codecs.
func EncodeFloat32Quantized(samples []float32, stepPhys float64, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("uvq: empty samples")
	}
	bits, i16, i32, err := QuantizeFloat32ToInt(samples, stepPhys)
	if err != nil {
		return nil, 0, err
	}
	return encodeIntegerizedInts(bits, i16, i32, stepPhys, 0, 0, blockCodec, sampleRate, segmentDurationSec)
}

// EncodeFloat64Quantized lossily compresses FLOAT64 using the same portable
// UVQ1 payload. The destination data type determines reconstruction precision.
func EncodeFloat64Quantized(samples []float64, stepPhys float64, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("uvq: empty samples")
	}
	bits, i16, i32, err := QuantizeFloat64ToInt(samples, stepPhys)
	if err != nil {
		return nil, 0, err
	}
	return encodeIntegerizedInts(bits, i16, i32, stepPhys, 0, 0, blockCodec, sampleRate, segmentDurationSec)
}

func encodeIntegerizedInts(bits int, i16 []int16, i32 []int32, stepPhys, offset float64, flags byte, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, uint8, error) {
	var inner []byte
	var innerAlgo wire.Algo
	var err error
	if bits == 16 {
		inner, innerAlgo, err = strategy.EncodeInt16(i16, blockCodec, sampleRate, segmentDurationSec)
	} else {
		inner, innerAlgo, err = strategy.EncodeInt32(i32, blockCodec, sampleRate, segmentDurationSec)
	}
	if err != nil {
		return nil, 0, err
	}
	if uint64(len(inner)) > uint64(^uint32(0)) {
		return nil, 0, fmt.Errorf("uvq: inner payload too large: %d", len(inner))
	}
	out := make([]byte, uvqHeaderSizeV2+len(inner))
	copy(out[0:4], uvqMagicV2)
	binary.LittleEndian.PutUint64(out[4:12], math.Float64bits(stepPhys))
	binary.LittleEndian.PutUint64(out[12:20], math.Float64bits(offset))
	if bits == 16 {
		out[20] = uvqBitsInt16
	} else {
		out[20] = uvqBitsInt24
	}
	out[21] = uint8(innerAlgo)
	out[22] = flags
	binary.LittleEndian.PutUint32(out[24:28], uint32(len(inner)))
	copy(out[28:], inner)
	return out, uint8(wire.AlgoUVQuantize), nil
}

func DecodeFloat32Quantized(payload []byte, numSamples int) ([]float32, error) {
	return DecodeFloat32QuantizedRange(payload, numSamples, 0, numSamples)
}

func DecodeFloat32QuantizedRange(payload []byte, numSamples, start, end int) ([]float32, error) {
	step, offset, bits, inner, innerAlgo, start, end, err := parseQuantizedPayload(payload, numSamples, start, end)
	if err != nil {
		return nil, err
	}
	if start == end {
		return nil, nil
	}

	out := make([]float32, end-start)
	switch bits {
	case uvqBitsInt16:
		raw, err := registry.DecodeInt16Range(wire.Algo(innerAlgo), inner, numSamples, start, end)
		if err != nil {
			return nil, err
		}
		for i, v := range raw {
			out[i] = float32(offset + float64(v)*step)
		}
	case uvqBitsInt24:
		raw, err := registry.DecodeInt32Range(wire.Algo(innerAlgo), inner, numSamples, start, end)
		if err != nil {
			return nil, err
		}
		for i, v := range raw {
			out[i] = float32(offset + float64(v)*step)
		}
	default:
		return nil, fmt.Errorf("uvq: unsupported bits code %d", bits)
	}
	return out, nil
}

// DecodeFloat64QuantizedRange reconstructs UVQ1 samples without narrowing them
// through float32 first.
func DecodeFloat64QuantizedRange(payload []byte, numSamples, start, end int) ([]float64, error) {
	step, offset, bits, inner, innerAlgo, start, end, err := parseQuantizedPayload(payload, numSamples, start, end)
	if err != nil {
		return nil, err
	}
	out := make([]float64, end-start)
	switch bits {
	case uvqBitsInt16:
		raw, err := registry.DecodeInt16Range(wire.Algo(innerAlgo), inner, numSamples, start, end)
		if err != nil {
			return nil, err
		}
		for i, value := range raw {
			out[i] = offset + float64(value)*step
		}
	case uvqBitsInt24:
		raw, err := registry.DecodeInt32Range(wire.Algo(innerAlgo), inner, numSamples, start, end)
		if err != nil {
			return nil, err
		}
		for i, value := range raw {
			out[i] = offset + float64(value)*step
		}
	default:
		return nil, fmt.Errorf("uvq: unsupported bits code %d", bits)
	}
	return out, nil
}

func parseQuantizedPayload(payload []byte, numSamples, start, end int) (float64, float64, byte, []byte, byte, int, int, error) {
	if len(payload) < 4 || numSamples <= 0 {
		return 0, 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid payload")
	}
	if start < 0 {
		start = 0
	}
	if end > numSamples {
		end = numSamples
	}
	if start > end {
		return 0, 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid range [%d:%d)", start, end)
	}
	var offset float64
	var bits, innerAlgo byte
	var innerOffset, innerLen int
	switch string(payload[:4]) {
	case uvqMagicV1:
		if len(payload) < uvqHeaderSizeV1 {
			return 0, 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid v1 payload")
		}
		bits, innerAlgo = payload[12], payload[13]
		innerOffset = uvqHeaderSizeV1
		innerLen = int(binary.LittleEndian.Uint32(payload[14:18]))
	case uvqMagicV2:
		if len(payload) < uvqHeaderSizeV2 {
			return 0, 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid v2 payload")
		}
		offset = math.Float64frombits(binary.LittleEndian.Uint64(payload[12:20]))
		bits, innerAlgo = payload[20], payload[21]
		if payload[22]&^byte(uvqFlagExact) != 0 || payload[23] != 0 {
			return 0, 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid v2 flags")
		}
		innerOffset = uvqHeaderSizeV2
		innerLen = int(binary.LittleEndian.Uint32(payload[24:28]))
	default:
		return 0, 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid magic")
	}
	step := math.Float64frombits(binary.LittleEndian.Uint64(payload[4:12]))
	if step <= 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		return 0, 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid stored step %v", step)
	}
	if math.IsNaN(offset) || math.IsInf(offset, 0) || innerLen <= 0 || innerOffset+innerLen != len(payload) {
		return 0, 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid inner payload")
	}
	return step, offset, bits, payload[innerOffset:], innerAlgo, start, end, nil
}
