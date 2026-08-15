package codec

import "github.com/eegdb/eegdb-codec/internal/codec/lossy"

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
	codec, err := lossy.ParseLossyCodec(value)
	return LossyCodec(codec), err
}

func ParseLossyCodecConfig(value string) (LossyCodec, LossyParams, error) {
	codec, params, err := lossy.ParseLossyCodecConfig(value)
	return LossyCodec(codec), publicLossyParams(params), err
}

func (c LossyCodec) String() string { return lossy.LossyCodec(c).String() }
func (c LossyCodec) IsUV() bool     { return c == LossyCodecUV }

func internalLossyParams(params LossyParams) lossy.LossyParams {
	return lossy.LossyParams{DWTLevels: params.DWTLevels, DWTThresholdRatio: params.DWTThresholdRatio, DCTKeepRatio: params.DCTKeepRatio, UVPrecision: params.UVPrecision}
}

func publicLossyParams(params lossy.LossyParams) LossyParams {
	return LossyParams{DWTLevels: params.DWTLevels, DWTThresholdRatio: params.DWTThresholdRatio, DCTKeepRatio: params.DCTKeepRatio, UVPrecision: params.UVPrecision}
}
