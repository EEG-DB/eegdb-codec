package common

// DataType encodings are part of the EEGDB wire and SSTable format.
const (
	DataTypeADC_RAW_INT16 = 0x01
	DataTypeADC_RAW_INT24 = 0x02
	DataTypeFLOAT32       = 0x03
	DataTypeFLOAT64       = 0x04
	DataTypeINT64         = 0x05
	DataTypeEVENT         = 0xFF
)

// Compression algorithms are stable wire codes.
const (
	CompressNone             = 0x00
	CompressDeltaBitPack     = 0x01
	CompressDeltaOfDeltaS8b  = 0x02
	CompressGorillaXOR       = 0x03
	CompressRLE              = 0x04
	CompressFrameBitPack     = 0x05
	CompressLZ4              = 0x10
	CompressZstd             = 0x11
	CompressFLAC             = 0x12
	CompressWavPack          = 0x13
	CompressMultiChannelFLAC = 0x14
	CompressDWTLossy         = 0x15
	CompressDCTLossy         = 0x16
	CompressPredictiveRice   = 0x17
	CompressMultiChannelRice = 0x18
	CompressGraphRice        = 0x19
	CompressUVQuantize       = 0x1A // float fixed-step µV quantize → int16/int24 PCM
)

const DefaultSegmentDurationSec = 1.0
