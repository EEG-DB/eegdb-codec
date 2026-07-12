package codec

import "github.com/eegdb/eegdb-codec/internal/codec/signal/framebp"

var (
	FrameBitPackCompressInt32         = framebp.FrameBitPackCompressInt32
	FrameBitPackDecompressInt32       = framebp.FrameBitPackDecompressInt32
	FrameBitPackDecompressInt32Range  = framebp.FrameBitPackDecompressInt32Range
)
