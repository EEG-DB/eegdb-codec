package compress

import (
	"fmt"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)
// EncodeLossyInt16 applies transform-based lossy encoding (DWT or DCT).
func EncodeLossyInt16(samples []int16, codec LossyCodec, sampleRate float64, params LossyParams) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("lossy: empty int16 samples")
	}
	if params == (LossyParams{}) {
		params = DefaultLossyParams()
	}
	switch codec {
	case LossyCodecDWT:
		p, err := encodeDWTLossyInt16(samples, sampleRate, params)
		return p, uint8(wire.AlgoDWTLossy), err
	case LossyCodecDCT:
		p, err := encodeDCTLossyInt16(samples, sampleRate, params)
		return p, uint8(wire.AlgoDCTLossy), err
	default:
		return nil, 0, fmt.Errorf("lossy: unsupported codec %s", codec.String())
	}
}

// EncodeLossyInt32 applies transform-based lossy encoding for INT24 wire samples.
func EncodeLossyInt32(samples []int32, codec LossyCodec, sampleRate float64, params LossyParams) ([]byte, uint8, error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("lossy: empty int32 samples")
	}
	if params == (LossyParams{}) {
		params = DefaultLossyParams()
	}
	switch codec {
	case LossyCodecDWT:
		p, err := encodeDWTLossyInt32(samples, sampleRate, params)
		return p, uint8(wire.AlgoDWTLossy), err
	case LossyCodecDCT:
		p, err := encodeDCTLossyInt32(samples, sampleRate, params)
		return p, uint8(wire.AlgoDCTLossy), err
	default:
		return nil, 0, fmt.Errorf("lossy: unsupported codec %s", codec.String())
	}
}

// EncodeLossyFloat32 applies uV-step quantize lossy encoding for FLOAT32 samples.
func EncodeLossyFloat32(samples []float32, lossy LossyCodec, sampleRate float64, params LossyParams, unit string, blockCodec codec.BlockCodec) ([]byte, uint8, error) {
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
	return EncodeFloat32Quantized(samples, step, blockCodec, sampleRate)
}
// DecodeLossyInt16Range decodes a lossy chunk; partial ranges decode the full chunk then slice.
func DecodeLossyInt16Range(payload []byte, algo uint8, numSamples, start, end int) ([]int16, error) {
	var (
		all []int16
		err error
	)
	switch wire.Algo(algo) {
	case wire.AlgoDWTLossy:
		all, err = decodeDWTLossyInt16(payload, numSamples)
	case wire.AlgoDCTLossy:
		all, err = decodeDCTLossyInt16(payload, numSamples)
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
func DecodeLossyInt32Range(payload []byte, algo uint8, numSamples, start, end int) ([]int32, error) {
	var (
		all []int32
		err error
	)
	switch wire.Algo(algo) {
	case wire.AlgoDWTLossy:
		all, err = decodeDWTLossyInt32(payload, numSamples)
	case wire.AlgoDCTLossy:
		all, err = decodeDCTLossyInt32(payload, numSamples)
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
