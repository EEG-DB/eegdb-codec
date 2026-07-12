package codec

import "github.com/eegdb/eegdb-codec/internal/codec/block"

// BlockCodec selects the optional secondary block compressor applied after
// signal-level encoding (Delta+BitPack, Gorilla, etc.).
type BlockCodec = block.BlockCodec

const (
	BlockCodecLZ4     = block.BlockCodecLZ4
	BlockCodecZstd    = block.BlockCodecZstd
	BlockCodecFLAC    = block.BlockCodecFLAC
	BlockCodecWavPack = block.BlockCodecWavPack
	BlockCodecBest    = block.BlockCodecBest
)

var (
	ParseBlockCodec  = block.ParseBlockCodec
	ValidBlockCodec  = block.ValidBlockCodec
)
