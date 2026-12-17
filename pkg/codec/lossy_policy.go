package codec

import "github.com/EEG-DB/eegdb-codec/internal/codec/lossy"

type LossyCodec int

type LossyParams struct {
	DWTLevels         int
	DWTThresholdRatio float64
	DCTKeepRatio      float64
	UVPrecision       float64
}

const (
	LossyCodecNone LossyCodec = iota
	LossyCodecDWT
	LossyCodecDCT
	LossyCodecUV
)

func DefaultLossyParams() LossyParams { return publicLossyParams(lossy.DefaultLossyParams()) }

func ParseLossyCodec(value string) (LossyCodec, error) {
	internal, err := lossy.ParseLossyCodec(value)
	return publicLossyCodec(internal), err
}

func ParseLossyCodecConfig(value string) (LossyCodec, LossyParams, error) {
	internal, params, err := lossy.ParseLossyCodecConfig(value)
	return publicLossyCodec(internal), publicLossyParams(params), err
}

func (c LossyCodec) String() string {
	switch c {
	case LossyCodecDWT:
		return "dwt"
	case LossyCodecDCT:
		return "dct"
	case LossyCodecUV:
		return "uv"
	default:
		return "none"
	}
}
func (c LossyCodec) IsUV() bool { return c == LossyCodecUV }

func publicLossyCodec(codec lossy.LossyCodec) LossyCodec {
	switch codec {
	case lossy.LossyCodecDWT:
		return LossyCodecDWT
	case lossy.LossyCodecDCT:
		return LossyCodecDCT
	case lossy.LossyCodecUV:
		return LossyCodecUV
	default:
		return LossyCodecNone
	}
}

func internalLossyParams(params LossyParams) lossy.LossyParams {
	return lossy.LossyParams{DWTLevels: params.DWTLevels, DWTThresholdRatio: params.DWTThresholdRatio, DCTKeepRatio: params.DCTKeepRatio, UVPrecision: params.UVPrecision}
}

func publicLossyParams(params lossy.LossyParams) LossyParams {
	return LossyParams{DWTLevels: params.DWTLevels, DWTThresholdRatio: params.DWTThresholdRatio, DCTKeepRatio: params.DCTKeepRatio, UVPrecision: params.UVPrecision}
}
