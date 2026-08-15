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
	codec, err := block.ParseBlockCodec(value)
	return BlockCodec(codec), err
}

func ValidBlockCodec(codec BlockCodec) bool { return block.ValidBlockCodec(block.BlockCodec(codec)) }

func (c BlockCodec) String() string { return block.BlockCodec(c).String() }

func internalBlockCodec(codec BlockCodec) block.BlockCodec { return block.BlockCodec(codec) }
