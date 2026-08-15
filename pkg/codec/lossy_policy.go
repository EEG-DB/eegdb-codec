package codec

import "github.com/eegdb/eegdb-codec/internal/codec/lossy"

type LossyCodec = lossy.LossyCodec
type LossyParams = lossy.LossyParams

const (
	LossyCodecNone = lossy.LossyCodecNone
	LossyCodecDWT  = lossy.LossyCodecDWT
	LossyCodecDCT  = lossy.LossyCodecDCT
	LossyCodecUV   = lossy.LossyCodecUV
)

var (
	DefaultLossyParams    = lossy.DefaultLossyParams
	ParseLossyCodec       = lossy.ParseLossyCodec
	ParseLossyCodecConfig = lossy.ParseLossyCodecConfig
)
