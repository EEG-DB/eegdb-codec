package block

import "fmt"

// BlockCodec 选择信号层之后的二级策略 / 格式路径。
// LZ4/Zstd：包裹已有信号 payload；FLAC/WavPack：改走格式层编码；
// Fast/Balanced/Smallest：自适应选择，分别偏向速度、综合收益和最小体积。
type BlockCodec int

const (
	BlockCodecLZ4 BlockCodec = iota
	BlockCodecZstd
	BlockCodecFLAC
	BlockCodecWavPack
	BlockCodecFast
	BlockCodecBalanced
	BlockCodecSmallest
)

func ParseBlockCodec(s string) (BlockCodec, error) {
	switch s {
	case "", "balanced":
		return BlockCodecBalanced, nil
	case "lz4":
		return BlockCodecLZ4, nil
	case "zstd":
		return BlockCodecZstd, nil
	case "flac":
		return BlockCodecFLAC, nil
	case "wavpack":
		return BlockCodecWavPack, nil
	case "fast":
		return BlockCodecFast, nil
	case "smallest":
		return BlockCodecSmallest, nil
	default:
		return BlockCodecBalanced, fmt.Errorf("unknown block codec %q (want lz4|zstd|flac|wavpack|fast|balanced|smallest)", s)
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
	case BlockCodecFast:
		return "fast"
	case BlockCodecBalanced:
		return "balanced"
	case BlockCodecSmallest:
		return "smallest"
	default:
		return "invalid"
	}
}

func ValidBlockCodec(c BlockCodec) bool {
	return c >= BlockCodecLZ4 && c <= BlockCodecSmallest
}

func IsAdaptive(c BlockCodec) bool {
	return c == BlockCodecFast || c == BlockCodecBalanced || c == BlockCodecSmallest
}
