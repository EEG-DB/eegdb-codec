package codec

import "github.com/eegdb/eegdb-codec/internal/codec/block"

// BlockCodec 选择信号层编码之后的二级块压缩策略。
// 例如 Delta+BitPack 产出后再试 LZ4/Zstd；FLAC/WavPack 则走格式层而非块包裹。
type BlockCodec int

const (
	BlockCodecLZ4 BlockCodec = iota
	BlockCodecZstd
	BlockCodecFLAC
	BlockCodecWavPack
	BlockCodecBest
)

func ParseBlockCodec(value string) (BlockCodec, error) {
	internal, err := block.ParseBlockCodec(value)
	return publicBlockCodec(internal), err
}

func ValidBlockCodec(codec BlockCodec) bool {
	switch codec {
	case BlockCodecLZ4, BlockCodecZstd, BlockCodecFLAC, BlockCodecWavPack, BlockCodecBest:
		return true
	default:
		return false
	}
}

func (c BlockCodec) String() string {
	switch c {
	case BlockCodecLZ4:
		return "lz4"
	case BlockCodecZstd:
		return "zstd"
	case BlockCodecFLAC:
		return "flac"
	case BlockCodecWavPack:
		return "wavpack"
	default:
		return "best"
	}
}

func internalBlockCodec(codec BlockCodec) block.BlockCodec {
	switch codec {
	case BlockCodecLZ4:
		return block.BlockCodecLZ4
	case BlockCodecZstd:
		return block.BlockCodecZstd
	case BlockCodecFLAC:
		return block.BlockCodecFLAC
	case BlockCodecWavPack:
		return block.BlockCodecWavPack
	case BlockCodecBest:
		return block.BlockCodecBest
	default:
		return block.BlockCodec(-1)
	}
}

func publicBlockCodec(codec block.BlockCodec) BlockCodec {
	switch codec {
	case block.BlockCodecLZ4:
		return BlockCodecLZ4
	case block.BlockCodecZstd:
		return BlockCodecZstd
	case block.BlockCodecFLAC:
		return BlockCodecFLAC
	case block.BlockCodecWavPack:
		return BlockCodecWavPack
	default:
		return BlockCodecBest
	}
}
