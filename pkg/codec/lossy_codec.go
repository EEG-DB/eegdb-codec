package codec

import (
	"fmt"

	lossyimpl "github.com/EEG-DB/eegdb-codec/internal/codec/lossy"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// EncodeLossyInt16 做变换域有损编码（DWT 或 DCT）。
func EncodeLossyInt16(samples []int16, lossy LossyCodec, sampleRate float64, params LossyParams) ([]byte, wire.Algo, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("lossy: empty int16 samples")
	}
	if params == (LossyParams{}) {
		params = DefaultLossyParams()
	}
	switch lossy {
	case LossyCodecDWT:
		p, err := lossyimpl.EncodeDWTInt16(samples, sampleRate, internalLossyParams(params))
		return p, wire.AlgoDWTLossy, err
	case LossyCodecDCT:
		p, err := lossyimpl.EncodeDCTInt16(samples, sampleRate, internalLossyParams(params))
		return p, wire.AlgoDCTLossy, err
	default:
		return nil, 0, fmt.Errorf("lossy: unsupported codec %s", lossy.String())
	}
}

// EncodeLossyInt32 对 INT24 线协议的 int32 采样做变换域有损编码。
func EncodeLossyInt32(samples []int32, lossy LossyCodec, sampleRate float64, params LossyParams) ([]byte, wire.Algo, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("lossy: empty int32 samples")
	}
	if params == (LossyParams{}) {
		params = DefaultLossyParams()
	}
	switch lossy {
	case LossyCodecDWT:
		p, err := lossyimpl.EncodeDWTInt32(samples, sampleRate, internalLossyParams(params))
		return p, wire.AlgoDWTLossy, err
	case LossyCodecDCT:
		p, err := lossyimpl.EncodeDCTInt32(samples, sampleRate, internalLossyParams(params))
		return p, wire.AlgoDCTLossy, err
	default:
		return nil, 0, fmt.Errorf("lossy: unsupported codec %s", lossy.String())
	}
}

// EncodeLossyFloat32 applies uV-step quantize lossy encoding for FLOAT32 samples.
func EncodeLossyFloat32(samples []float32, lossy LossyCodec, sampleRate, segmentDurationSec float64, params LossyParams, unit string, blockCodec BlockCodec) ([]byte, wire.Algo, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("lossy: empty float32 samples")
	}
	if lossy != LossyCodecUV {
		return nil, 0, fmt.Errorf("lossy: float32 only supports uv quantize, got %s", lossy.String())
	}
	if params == (LossyParams{}) || params.UVPrecision <= 0 {
		params = DefaultLossyParams()
	}
	step, err := StepPhysFromUVPrecision(params.UVPrecision, unit)
	if err != nil {
		return nil, 0, err
	}
	return EncodeFloat32IntegerizedLossy(samples, step/2, blockCodec, sampleRate, segmentDurationSec)
}

// EncodeLossyFloat64 applies uV-step quantization to FLOAT64 samples.
func EncodeLossyFloat64(samples []float64, lossy LossyCodec, sampleRate, segmentDurationSec float64, params LossyParams, unit string, blockCodec BlockCodec) ([]byte, wire.Algo, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("lossy: empty float64 samples")
	}
	if lossy != LossyCodecUV {
		return nil, 0, fmt.Errorf("lossy: float64 only supports uv quantize, got %s", lossy.String())
	}
	if params == (LossyParams{}) || params.UVPrecision <= 0 {
		params = DefaultLossyParams()
	}
	step, err := StepPhysFromUVPrecision(params.UVPrecision, unit)
	if err != nil {
		return nil, 0, err
	}
	return EncodeFloat64IntegerizedLossy(samples, step/2, blockCodec, sampleRate, segmentDurationSec)
}

// DecodeLossyInt16Range decodes a lossy chunk; partial ranges decode the full chunk then slice.
func DecodeLossyInt16Range(payload []byte, algo wire.Algo, numSamples, start, end int) ([]int16, error) {
	var (
		all []int16
		err error
	)
	switch algo {
	case wire.AlgoDWTLossy:
		all, err = lossyimpl.DecodeDWTInt16(payload, numSamples)
	case wire.AlgoDCTLossy:
		all, err = lossyimpl.DecodeDCTInt16(payload, numSamples)
	default:
		return nil, fmt.Errorf("lossy: unsupported int16 algo %d", algo)
	}
	if err != nil {
		return nil, err
	}
	if start < 0 {
		start = 0
	}
	if end > len(all) {
		end = len(all)
	}
	if start > end {
		return nil, fmt.Errorf("lossy: invalid range [%d:%d)", start, end)
	}
	return all[start:end], nil
}

// DecodeLossyInt32Range decodes a lossy INT24 chunk; partial ranges decode the full chunk then slice.
func DecodeLossyInt32Range(payload []byte, algo wire.Algo, numSamples, start, end int) ([]int32, error) {
	var (
		all []int32
		err error
	)
	switch algo {
	case wire.AlgoDWTLossy:
		all, err = lossyimpl.DecodeDWTInt32(payload, numSamples)
	case wire.AlgoDCTLossy:
		all, err = lossyimpl.DecodeDCTInt32(payload, numSamples)
	default:
		return nil, fmt.Errorf("lossy: unsupported int32 algo %d", algo)
	}
	if err != nil {
		return nil, err
	}
	if start < 0 {
		start = 0
	}
	if end > len(all) {
		end = len(all)
	}
	if start > end {
		return nil, fmt.Errorf("lossy: invalid range [%d:%d)", start, end)
	}
	return all[start:end], nil
}
