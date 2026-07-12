package block

import "fmt"

// BlockCodec selects the optional secondary block compressor applied after
// signal-level encoding (Delta+BitPack, Gorilla, etc.).
type BlockCodec int

const (
	BlockCodecLZ4 BlockCodec = iota
	BlockCodecZstd
	BlockCodecFLAC
	BlockCodecWavPack
	BlockCodecBest
)

func ParseBlockCodec(s string) (BlockCodec, error) {
	switch s {
	case "", "best":
		return BlockCodecBest, nil
	case "lz4":
		return BlockCodecLZ4, nil
	case "zstd":
		return BlockCodecZstd, nil
	case "flac":
		return BlockCodecFLAC, nil
	case "wavpack":
		return BlockCodecWavPack, nil
	default:
		return BlockCodecBest, fmt.Errorf("unknown block codec %q (want lz4|zstd|flac|wavpack|best)", s)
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

func ValidBlockCodec(c BlockCodec) bool {
	return c >= BlockCodecLZ4 && c <= BlockCodecBest
}
