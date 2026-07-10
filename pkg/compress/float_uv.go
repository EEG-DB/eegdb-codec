package compress

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/eegdb/eegdb-codec/pkg/common"
)

const (
	uvqMagic           = "UVQ1"
	uvqHeaderSize      = 4 + 8 + 1 + 1 + 4 // magic + step + bits + innerAlgo + innerLen
	uvqBitsInt16      = 1
	uvqBitsInt24      = 2
)

// StepPhysFromUVPrecision converts a µV precision into a step in the sample's physical unit.
// unit ""/"uV"/"µV" → step = precisionUV; "V" → precisionUV * 1e-6.
func StepPhysFromUVPrecision(precisionUV float64, unit string) (float64, error) {
	if precisionUV <= 0 || math.IsNaN(precisionUV) || math.IsInf(precisionUV, 0) {
		return 0, fmt.Errorf("uvq: invalid precision_uv %v", precisionUV)
	}
	u := strings.ToLower(strings.TrimSpace(unit))
	u = strings.ReplaceAll(u, "µ", "u")
	switch u {
	case "", "uv":
		return precisionUV, nil
	case "v":
		return precisionUV * 1e-6, nil
	default:
		// Treat unknown as uV; callers may warn.
		return precisionUV, nil
	}
}

// QuantizeFloat32ToInt applies fixed-step quantization and picks INT16 or INT24.
// Returns bits (16 or 24), int16 slice (if bits==16), int32 slice (if bits==24), and step.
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

// EncodeFloat32Quantized lossily compresses float32 by fixed-step quantize → int16/int24 PCM codecs.
// stepPhys is in the same units as samples. Wire algo is CompressUVQuantize (0x1A).
func EncodeFloat32Quantized(samples []float32, stepPhys float64, codec BlockCodec, sampleRate float64) ([]byte, uint8, error) {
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
		inner, innerAlgo, err = EncodeInt16SamplesWithCodec(i16, codec, sampleRate)
	} else {
		inner, innerAlgo, err = EncodeInt32SamplesWithCodec(i32, codec, sampleRate)
		if err == nil {
			if frame, ferr := FrameBitPackCompressInt32(i32); ferr == nil && len(frame) < len(inner) {
				inner, innerAlgo = frame, commonCompressFrameBitPack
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
	return out, common.CompressUVQuantize, nil
}

// DecodeFloat32Quantized reconstructs float32 samples from a UVQ payload.
func DecodeFloat32Quantized(payload []byte, numSamples int) ([]float32, error) {
	return DecodeFloat32QuantizedRange(payload, numSamples, 0, numSamples)
}

// DecodeFloat32QuantizedRange reconstructs samples[start:end).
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
