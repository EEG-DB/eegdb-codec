package codec

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/framebp"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

const (
	uvqMagic      = "UVQ1"
	uvqHeaderSize = 4 + 8 + 1 + 1 + 4 // magic + step + bits + innerAlgo + innerLen
	uvqBitsInt16  = 1
	uvqBitsInt24  = 2
)

// StepPhysFromUVPrecision 把「微伏精度」换算成采样物理单位下的量化步长。
// unit 为 ""/"uV" 时直接用 precisionUV；"V" 时乘 1e-6。
func StepPhysFromUVPrecision(precisionUV float64, unit string) (float64, error) {
	if precisionUV <= 0 || math.IsNaN(precisionUV) || math.IsInf(precisionUV, 0) {
		return 0, fmt.Errorf("uvq: invalid precision_uv %v", precisionUV)
	}
	u := strings.ToLower(strings.TrimSpace(unit))
	u = strings.ReplaceAll(u, "\u00b5", "u")
	switch u {
	case "", "uv":
		return precisionUV, nil
	case "v":
		return precisionUV * 1e-6, nil
	default:
		return precisionUV, nil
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
	q := make([]int64, len(samples))
	var peak int64
	for i, v := range samples {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return 0, nil, nil, fmt.Errorf("uvq: non-finite sample at %d", i)
		}
		qi := int64(math.Round(float64(v) / stepPhys))
		q[i] = qi
		a := qi
		if a < 0 {
			a = -a
		}
		if a > peak {
			peak = a
		}
	}
	if peak <= 32767 {
		out := make([]int16, len(q))
		for i, qi := range q {
			if qi < -32768 {
				qi = -32768
			} else if qi > 32767 {
				qi = 32767
			}
			out[i] = int16(qi)
		}
		return 16, out, nil, nil
	}
	out := make([]int32, len(q))
	for i, qi := range q {
		if qi < -8388608 {
			qi = -8388608
		} else if qi > 8388607 {
			qi = 8388607
		}
		out[i] = int32(qi)
	}
	return 24, nil, out, nil
}

// QuantizeFloat64ToInt is the FLOAT64 counterpart of QuantizeFloat32ToInt.
func QuantizeFloat64ToInt(samples []float64, stepPhys float64) (bits int, i16 []int16, i32 []int32, err error) {
	if stepPhys <= 0 || math.IsNaN(stepPhys) || math.IsInf(stepPhys, 0) {
		return 0, nil, nil, fmt.Errorf("uvq: invalid step %v", stepPhys)
	}
	if len(samples) == 0 {
		return 16, nil, nil, nil
	}
	quantized := make([]int64, len(samples))
	var peak int64
	for i, value := range samples {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, nil, nil, fmt.Errorf("uvq: non-finite sample at %d", i)
		}
		q := int64(math.Round(value / stepPhys))
		quantized[i] = q
		absolute := q
		if absolute < 0 {
			absolute = -absolute
		}
		if absolute > peak {
			peak = absolute
		}
	}
	if peak <= 32767 {
		out := make([]int16, len(quantized))
		for i, value := range quantized {
			out[i] = int16(value)
		}
		return 16, out, nil, nil
	}
	out := make([]int32, len(quantized))
	for i, value := range quantized {
		if value < -8388608 {
			value = -8388608
		} else if value > 8388607 {
			value = 8388607
		}
		out[i] = int32(value)
	}
	return 24, nil, out, nil
}

// EncodeFloat32Quantized lossily compresses float32 by fixed-step quantize to int16/int24 PCM codecs.
func EncodeFloat32Quantized(samples []float32, stepPhys float64, blockCodec BlockCodec, sampleRate float64) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("uvq: empty samples")
	}
	bits, i16, i32, err := QuantizeFloat32ToInt(samples, stepPhys)
	if err != nil {
		return nil, 0, err
	}
	var inner []byte
	var innerAlgo uint8
	if bits == 16 {
		inner, innerAlgo, err = EncodeInt16SamplesWithCodec(i16, blockCodec, sampleRate)
	} else {
		inner, innerAlgo, err = EncodeInt32SamplesWithCodec(i32, blockCodec, sampleRate)
		if err == nil {
			if frame, ferr := framebp.FrameBitPackCompressInt32(i32); ferr == nil && len(frame) < len(inner) {
				inner, innerAlgo = frame, uint8(wire.AlgoFrameBitPack)
			}
		}
	}
	if err != nil {
		return nil, 0, err
	}

	out := make([]byte, uvqHeaderSize+len(inner))
	copy(out[0:4], uvqMagic)
	binary.LittleEndian.PutUint64(out[4:12], math.Float64bits(stepPhys))
	if bits == 16 {
		out[12] = uvqBitsInt16
	} else {
		out[12] = uvqBitsInt24
	}
	out[13] = innerAlgo
	binary.LittleEndian.PutUint32(out[14:18], uint32(len(inner)))
	copy(out[18:], inner)
	return out, uint8(wire.AlgoUVQuantize), nil
}

// EncodeFloat64Quantized lossily compresses FLOAT64 using the same portable
// UVQ1 payload. The destination data type determines reconstruction precision.
func EncodeFloat64Quantized(samples []float64, stepPhys float64, blockCodec BlockCodec, sampleRate float64) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("uvq: empty samples")
	}
	bits, i16, i32, err := QuantizeFloat64ToInt(samples, stepPhys)
	if err != nil {
		return nil, 0, err
	}
	return encodeQuantizedInts(bits, i16, i32, stepPhys, blockCodec, sampleRate)
}

func encodeQuantizedInts(bits int, i16 []int16, i32 []int32, stepPhys float64, blockCodec BlockCodec, sampleRate float64) ([]byte, uint8, error) {
	var inner []byte
	var innerAlgo uint8
	var err error
	if bits == 16 {
		inner, innerAlgo, err = EncodeInt16SamplesWithCodec(i16, blockCodec, sampleRate)
	} else {
		inner, innerAlgo, err = EncodeInt32SamplesWithCodec(i32, blockCodec, sampleRate)
		if err == nil {
			if frame, frameErr := framebp.FrameBitPackCompressInt32(i32); frameErr == nil && len(frame) < len(inner) {
				inner, innerAlgo = frame, uint8(wire.AlgoFrameBitPack)
			}
		}
	}
	if err != nil {
		return nil, 0, err
	}
	out := make([]byte, uvqHeaderSize+len(inner))
	copy(out[0:4], uvqMagic)
	binary.LittleEndian.PutUint64(out[4:12], math.Float64bits(stepPhys))
	if bits == 16 {
		out[12] = uvqBitsInt16
	} else {
		out[12] = uvqBitsInt24
	}
	out[13] = innerAlgo
	binary.LittleEndian.PutUint32(out[14:18], uint32(len(inner)))
	copy(out[18:], inner)
	return out, uint8(wire.AlgoUVQuantize), nil
}

func DecodeFloat32Quantized(payload []byte, numSamples int) ([]float32, error) {
	return DecodeFloat32QuantizedRange(payload, numSamples, 0, numSamples)
}

func DecodeFloat32QuantizedRange(payload []byte, numSamples, start, end int) ([]float32, error) {
	if len(payload) < uvqHeaderSize {
		return nil, fmt.Errorf("uvq: payload too short")
	}
	if string(payload[0:4]) != uvqMagic {
		return nil, fmt.Errorf("uvq: bad magic")
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("uvq: invalid numSamples %d", numSamples)
	}
	if start < 0 {
		start = 0
	}
	if end > numSamples {
		end = numSamples
	}
	if start > end {
		return nil, fmt.Errorf("uvq: invalid range [%d:%d)", start, end)
	}
	if start == end {
		return nil, nil
	}

	step := math.Float64frombits(binary.LittleEndian.Uint64(payload[4:12]))
	if step <= 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		return nil, fmt.Errorf("uvq: invalid stored step %v", step)
	}
	bits := payload[12]
	innerAlgo := payload[13]
	innerLen := int(binary.LittleEndian.Uint32(payload[14:18]))
	if 18+innerLen > len(payload) {
		return nil, fmt.Errorf("uvq: truncated inner payload")
	}
	inner := payload[18 : 18+innerLen]

	out := make([]float32, end-start)
	switch bits {
	case uvqBitsInt16:
		raw, err := DecodeInt16SamplesRange(inner, innerAlgo, numSamples, start, end)
		if err != nil {
			return nil, err
		}
		for i, v := range raw {
			out[i] = float32(float64(v) * step)
		}
	case uvqBitsInt24:
		raw, err := DecodeInt32SamplesRange(inner, innerAlgo, numSamples, start, end)
		if err != nil {
			return nil, err
		}
		for i, v := range raw {
			out[i] = float32(float64(v) * step)
		}
	default:
		return nil, fmt.Errorf("uvq: unsupported bits code %d", bits)
	}
	return out, nil
}

// DecodeFloat64QuantizedRange reconstructs UVQ1 samples without narrowing them
// through float32 first.
func DecodeFloat64QuantizedRange(payload []byte, numSamples, start, end int) ([]float64, error) {
	step, bits, inner, innerAlgo, start, end, err := parseQuantizedPayload(payload, numSamples, start, end)
	if err != nil {
		return nil, err
	}
	out := make([]float64, end-start)
	switch bits {
	case uvqBitsInt16:
		raw, err := DecodeInt16SamplesRange(inner, innerAlgo, numSamples, start, end)
		if err != nil {
			return nil, err
		}
		for i, value := range raw {
			out[i] = float64(value) * step
		}
	case uvqBitsInt24:
		raw, err := DecodeInt32SamplesRange(inner, innerAlgo, numSamples, start, end)
		if err != nil {
			return nil, err
		}
		for i, value := range raw {
			out[i] = float64(value) * step
		}
	default:
		return nil, fmt.Errorf("uvq: unsupported bits code %d", bits)
	}
	return out, nil
}

func parseQuantizedPayload(payload []byte, numSamples, start, end int) (float64, byte, []byte, byte, int, int, error) {
	if len(payload) < uvqHeaderSize || string(payload[:4]) != uvqMagic || numSamples <= 0 {
		return 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid payload")
	}
	if start < 0 {
		start = 0
	}
	if end > numSamples {
		end = numSamples
	}
	if start > end {
		return 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid range [%d:%d)", start, end)
	}
	step := math.Float64frombits(binary.LittleEndian.Uint64(payload[4:12]))
	if step <= 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		return 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid stored step %v", step)
	}
	innerLen := int(binary.LittleEndian.Uint32(payload[14:18]))
	if innerLen <= 0 || 18+innerLen != len(payload) {
		return 0, 0, nil, 0, 0, 0, fmt.Errorf("uvq: invalid inner payload")
	}
	return step, payload[12], payload[18:], payload[13], start, end, nil
}
