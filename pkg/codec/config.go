package codec

import "github.com/eegdb/eegdb-codec/internal/codec/block"

// BlockCodec 选择信号层编码之后的二级块压缩策略。
// 例如 Delta+BitPack 产出后再试 LZ4/Zstd；FLAC/WavPack 则走格式层而非块包裹。
type BlockCodec = block.BlockCodec

const (
	BlockCodecLZ4     = block.BlockCodecLZ4     // 强制 LZ4 块层
	BlockCodecZstd    = block.BlockCodecZstd    // 强制 Zstd 块层
	BlockCodecFLAC    = block.BlockCodecFLAC    // 走 FLAC 格式编码
	BlockCodecWavPack = block.BlockCodecWavPack // 走 WavPack 格式编码
	BlockCodecBest    = block.BlockCodecBest    // 多候选比大小取最短
)

var (
	ParseBlockCodec = block.ParseBlockCodec
	ValidBlockCodec = block.ValidBlockCodec
)
