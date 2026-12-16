package wire

// Algo identifies the compression algorithm stored in EEGDB wire/SSTable metadata.
//
// Data payloads are decoded by routing this one-byte value to the matching
// decoder in internal/codec/registry. The payload alone is not enough to choose
// the decoder, so every caller that stores bytes must also store Algo.
//
// Ranges:
// - 0x01..0x05 and 0x17..0x20: signal/business-layer codecs
// - 0x10..0x11: secondary block wrappers around an inner signal payload
// - 0x12..0x14: self-contained audio/container codecs
// - 0x15..0x16: transform/lossy codecs
type Algo uint8

const (
	AlgoNone             Algo = 0x00 // uncompressed passthrough
	AlgoDeltaBitPack     Algo = 0x01 // delta + bitpack for PCM-like integer signals
	AlgoDeltaOfDeltaS8b  Algo = 0x02 // delta-of-delta + Simple8b for int64 sequences
	AlgoGorillaXOR       Algo = 0x03 // Gorilla-style XOR compression for floats
	AlgoRLE              Algo = 0x04 // dictionary/RLE event encoding
	AlgoFrameBitPack     Algo = 0x05 // frame bitpack for int32
	AlgoLZ4              Algo = 0x10 // block wrapper: LZ4 around an inner signal payload
	AlgoZstd             Algo = 0x11 // block wrapper: Zstd around an inner signal payload
	AlgoFLAC             Algo = 0x12 // single-channel FLAC PCM
	AlgoWavPack          Algo = 0x13 // single-channel WavPack PCM
	AlgoMultiChannelFLAC Algo = 0x14 // multi-channel FLAC bundle (MCFB)
	AlgoDWTLossy         Algo = 0x15 // DWT lossy transform codec
	AlgoDCTLossy         Algo = 0x16 // DCT lossy transform codec
	AlgoPredictiveRice   Algo = 0x17 // predictive residual + Rice coding
	AlgoMultiChannelRice Algo = 0x18 // multi-channel Rice bundle
	AlgoGraphRice        Algo = 0x19 // graph-structured channel Rice coding
	AlgoUVQuantize       Algo = 0x1A // float quantization to uV-step int16/int24 PCM
	AlgoAdaptivePCM      Algo = 0x1B // frame-adaptive delta/Rice/patched-bitpack PCM
	AlgoLPCRice          Algo = 0x1C // partitioned linear prediction + Rice residuals
	AlgoSharedHuffman    Algo = 0x1D // self-contained framed PCM with a shared Huffman model
	AlgoSharedHuffmanRef Algo = 0x1E // framed PCM referencing a container-managed Huffman model
	AlgoColumnar         Algo = 0x1F // discrete or independently shuffled integer frames
	AlgoRANS             Algo = 0x20 // predictive PCM with a per-chunk rANS distribution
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
	case AlgoAdaptivePCM:
		return "adaptive-pcm"
	case AlgoLPCRice:
		return "lpc-rice"
	case AlgoSharedHuffman:
		return "shared-huffman"
	case AlgoRANS:
		return "rans"
	case AlgoColumnar:
		return "columnar"
	case AlgoSharedHuffmanRef:
		return "shared-huffman-ref"
	default:
		return "unknown"
	}
}
