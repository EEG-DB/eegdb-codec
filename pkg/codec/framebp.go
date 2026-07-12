package codec

import "github.com/eegdb/eegdb-codec/internal/codec/signal/framebp"

// Frame BitPack（algo 0x05）公开转发：按帧对 int32 做位打包，支持区间解码。
var (
	FrameBitPackCompressInt32        = framebp.FrameBitPackCompressInt32
	FrameBitPackDecompressInt32      = framebp.FrameBitPackDecompressInt32
	FrameBitPackDecompressInt32Range = framebp.FrameBitPackDecompressInt32Range
)
