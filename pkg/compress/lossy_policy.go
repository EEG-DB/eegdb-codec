package compress

import "fmt"

// LossyCodec selects transform-based lossy signal encoding (DESIGN §6.5).
type LossyCodec int

const (
	LossyCodecNone LossyCodec = iota
	LossyCodecDWT
	LossyCodecDCT
	LossyCodecUV // fixed µV-step quantize for FLOAT (see LossyParams.UVPrecision)
)

// LossyParams tunes transform-based lossy codecs.
type LossyParams struct {
	DWTLevels         int     // Haar decomposition levels (default 3)
	DWTThresholdRatio float64 // zero details with |c| < ratio*max|detail| (default 0.05)
	DCTKeepRatio      float64 // fraction of DCT coefficients kept by magnitude (default 0.15)
	UVPrecision       float64 // µV step for LossyCodecUV (1, 0.1, 0.01, 0.001)
}

func DefaultLossyParams() LossyParams {
	return LossyParams{
		DWTLevels:         3,
		DWTThresholdRatio: 0.05,
		DCTKeepRatio:      0.15,
		UVPrecision:       0.1,
	}
}

// ParseLossyCodec parses import_lossy_codec config (""|none|dwt|dct|uv1|uv0.1|uv0.01|uv0.001).
// For uv* modes, use ParseLossyCodecConfig to also obtain UVPrecision.
func ParseLossyCodec(s string) (LossyCodec, error) {
	c, _, err := ParseLossyCodecConfig(s)
	return c, err
}

// ParseLossyCodecConfig parses lossy codec name and fills UVPrecision for uv* modes.
func ParseLossyCodecConfig(s string) (LossyCodec, LossyParams, error) {
	params := DefaultLossyParams()
	switch s {
	case "", "none", "off":
		return LossyCodecNone, params, nil
	case "dwt":
		return LossyCodecDWT, params, nil
	case "dct":
		return LossyCodecDCT, params, nil
	case "uv", "uv0.1":
		params.UVPrecision = 0.1
		return LossyCodecUV, params, nil
	case "uv1":
		params.UVPrecision = 1.0
		return LossyCodecUV, params, nil
	case "uv0.01":
		params.UVPrecision = 0.01
		return LossyCodecUV, params, nil
	case "uv0.001":
		params.UVPrecision = 0.001
		return LossyCodecUV, params, nil
	default:
		return LossyCodecNone, params, fmt.Errorf("unknown lossy codec %q (want none|dwt|dct|uv1|uv0.1|uv0.01|uv0.001)", s)
	}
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

// UVPrecision reports whether this codec is a µV-quantize mode.
func (c LossyCodec) IsUV() bool {
	return c == LossyCodecUV
}
