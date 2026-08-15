package codec

import "github.com/eegdb/eegdb-codec/internal/codec/lossy"

var (
	StepPhysFromUVPrecision     = lossy.StepPhysFromUVPrecision
	QuantizeFloat32ToInt        = lossy.QuantizeFloat32ToInt
	QuantizeFloat64ToInt        = lossy.QuantizeFloat64ToInt
	EncodeFloat32Quantized      = lossy.EncodeFloat32Quantized
	EncodeFloat64Quantized      = lossy.EncodeFloat64Quantized
	DecodeFloat32Quantized      = lossy.DecodeFloat32Quantized
	DecodeFloat32QuantizedRange = lossy.DecodeFloat32QuantizedRange
	DecodeFloat64QuantizedRange = lossy.DecodeFloat64QuantizedRange
)
