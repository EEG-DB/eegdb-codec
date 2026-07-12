package block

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
