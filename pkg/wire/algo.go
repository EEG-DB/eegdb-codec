package wire

// Algo identifies a compression algorithm on the EEGDB wire.
type Algo uint8

const (
	AlgoNone             Algo = 0x00
	AlgoDeltaBitPack     Algo = 0x01
	AlgoDeltaOfDeltaS8b  Algo = 0x02
	AlgoGorillaXOR       Algo = 0x03
	AlgoRLE              Algo = 0x04
	AlgoFrameBitPack     Algo = 0x05
	AlgoLZ4              Algo = 0x10
	AlgoZstd             Algo = 0x11
	AlgoFLAC             Algo = 0x12
	AlgoWavPack          Algo = 0x13
	AlgoMultiChannelFLAC Algo = 0x14
	AlgoDWTLossy         Algo = 0x15
	AlgoDCTLossy         Algo = 0x16
	AlgoPredictiveRice   Algo = 0x17
	AlgoMultiChannelRice Algo = 0x18
	AlgoGraphRice        Algo = 0x19
	AlgoUVQuantize       Algo = 0x1A // float fixed-step µV quantize → int16/int24 PCM
)

func (a Algo) String() string {
	switch a {
	case AlgoNone:
		return "none"
	case AlgoDeltaBitPack:
		return "delta-bitpack"
	case AlgoDeltaOfDeltaS8b:
		return "delta-of-delta-s8b"
	case AlgoGorillaXOR:
		return "gorilla-xor"
	case AlgoRLE:
		return "rle"
	case AlgoFrameBitPack:
		return "frame-bitpack"
	case AlgoLZ4:
		return "lz4"
	case AlgoZstd:
		return "zstd"
	case AlgoFLAC:
		return "flac"
	case AlgoWavPack:
		return "wavpack"
	case AlgoMultiChannelFLAC:
		return "multi-channel-flac"
	case AlgoDWTLossy:
		return "dwt-lossy"
	case AlgoDCTLossy:
		return "dct-lossy"
	case AlgoPredictiveRice:
		return "predictive-rice"
	case AlgoMultiChannelRice:
		return "multi-channel-rice"
	case AlgoGraphRice:
		return "graph-rice"
	case AlgoUVQuantize:
		return "uv-quantize"
	default:
		return "unknown"
	}
}
