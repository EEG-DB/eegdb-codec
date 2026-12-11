package block

import (
	"fmt"
	"github.com/klauspost/compress/zstd"
	"sync"
)

var boundedZstdOnce sync.Once
var boundedZstdDec *zstd.Decoder

// CompressZstdRaw ZSTD-compresses a buffer using the shared encoder.
func CompressZstdRaw(src []byte) []byte {
	initZstd()
	return zstdEnc.EncodeAll(src, nil)
}

// DecompressZstdRaw ZSTD-decompresses a buffer using the shared decoder.
func DecompressZstdRaw(src []byte) ([]byte, error) {
	initZstd()
	return zstdDec.DecodeAll(src, nil)
}

// DecompressZstdRawBounded limits actual decoded bytes, including when the
// Zstd frame's own content length disagrees with an enclosing frame header.
// It is intended for small independent frames of at most 1 MiB.
func DecompressZstdRawBounded(src []byte, size int) ([]byte, error) {
	if size < 1 || size > 1<<20 {
		return nil, fmt.Errorf("invalid bounded Zstd size")
	}
	boundedZstdOnce.Do(func() {
		var err error
		boundedZstdDec, err = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(1<<20), zstd.WithDecoderConcurrency(1), zstd.WithDecodeAllCapLimit(true))
		if err != nil {
			panic(err)
		}
	})
	return boundedZstdDec.DecodeAll(src, make([]byte, 0, size))
}
