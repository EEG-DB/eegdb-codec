package block

import (
	"encoding/binary"
	"fmt"
	"sync"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
)

var (
	zstdEnc  *zstd.Encoder
	zstdDec  *zstd.Decoder
	zstdOnce sync.Once
)

func initZstd() {
	zstdOnce.Do(func() {
		var err error
		zstdEnc, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
		if err != nil {
			panic(fmt.Sprintf("zstd encoder: %v", err))
		}
		zstdDec, err = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(MaxInnerSize))
		if err != nil {
			panic(fmt.Sprintf("zstd decoder: %v", err))
		}
	})
}

// Wrap applies the configured secondary compressor over a signal-level payload.
func Wrap(inner []byte, signalAlgo wire.Algo, blockCodec codec.BlockCodec) ([]byte, wire.Algo, error) {
	switch blockCodec {
	case codec.BlockCodecLZ4:
		return wrapLZ4(inner, signalAlgo)
	case codec.BlockCodecZstd:
		return wrapZstd(inner, signalAlgo)
	case codec.BlockCodecBest:
		bestPayload := inner
		bestAlgo := signalAlgo

		if lz4Payload, lz4Algo, err := wrapLZ4(inner, signalAlgo); err == nil && len(lz4Payload) < len(bestPayload) {
			bestPayload, bestAlgo = lz4Payload, lz4Algo
		}
		if zstdPayload, zstdAlgo, err := wrapZstd(inner, signalAlgo); err == nil && len(zstdPayload) < len(bestPayload) {
			bestPayload, bestAlgo = zstdPayload, zstdAlgo
		}
		return bestPayload, bestAlgo, nil
	default:
		return inner, signalAlgo, nil
	}
}

func wrapLZ4(inner []byte, signalAlgo wire.Algo) ([]byte, wire.Algo, error) {
	lz4Bound := lz4.CompressBlockBound(len(inner))
	buf := make([]byte, InnerLenSize+lz4Bound)
	binary.LittleEndian.PutUint32(buf[:InnerLenSize], uint32(len(inner)))
	n, err := lz4.CompressBlock(inner, buf[InnerLenSize:], nil)
	if err != nil {
		return nil, 0, fmt.Errorf("lz4 compress: %w", err)
	}
	out := append([]byte(nil), buf[:InnerLenSize+n]...)
	if len(out) < len(inner) {
		return out, wire.AlgoLZ4, nil
	}
	return inner, signalAlgo, nil
}

func wrapZstd(inner []byte, signalAlgo wire.Algo) ([]byte, wire.Algo, error) {
	initZstd()
	compressed := zstdEnc.EncodeAll(inner, nil)
	out := make([]byte, InnerLenSize+len(compressed))
	binary.LittleEndian.PutUint32(out[:InnerLenSize], uint32(len(inner)))
	copy(out[InnerLenSize:], compressed)
	if len(out) < len(inner) {
		return out, wire.AlgoZstd, nil
	}
	return inner, signalAlgo, nil
}

// Unwrap removes LZ4 or Zstd block compression.
func Unwrap(payload []byte, algo wire.Algo, maxInnerLen int) ([]byte, error) {
	if maxInnerLen <= 0 || maxInnerLen > MaxInnerSize {
		maxInnerLen = MaxInnerSize
	}
	switch algo {
	case wire.AlgoLZ4:
		return lz4Unwrap(payload, maxInnerLen)
	case wire.AlgoZstd:
		return zstdUnwrap(payload, maxInnerLen)
	default:
		return nil, fmt.Errorf("unsupported block compression algo: %d", algo)
	}
}

func lz4Unwrap(payload []byte, maxInnerLen int) ([]byte, error) {
	if len(payload) < InnerLenSize {
		return nil, fmt.Errorf("lz4 payload too short: %d bytes", len(payload))
	}
	innerLen := int(binary.LittleEndian.Uint32(payload[:InnerLenSize]))
	if innerLen <= 0 {
		return nil, fmt.Errorf("invalid lz4 inner length: %d", innerLen)
	}
	if innerLen > maxInnerLen {
		return nil, fmt.Errorf("lz4 inner length %d exceeds limit %d", innerLen, maxInnerLen)
	}
	lz4Data := payload[InnerLenSize:]
	dst := make([]byte, innerLen)
	n, err := lz4.UncompressBlock(lz4Data, dst)
	if err != nil {
		return nil, fmt.Errorf("lz4 uncompress: %w", err)
	}
	if n != innerLen {
		return nil, fmt.Errorf("lz4 uncompress size mismatch: got %d want %d", n, innerLen)
	}
	return dst, nil
}

func zstdUnwrap(payload []byte, maxInnerLen int) ([]byte, error) {
	initZstd()
	if len(payload) < InnerLenSize {
		return nil, fmt.Errorf("zstd payload too short: %d bytes", len(payload))
	}
	innerLen := int(binary.LittleEndian.Uint32(payload[:InnerLenSize]))
	if innerLen <= 0 {
		return nil, fmt.Errorf("invalid zstd inner length: %d", innerLen)
	}
	if innerLen > maxInnerLen {
		return nil, fmt.Errorf("zstd inner length %d exceeds limit %d", innerLen, maxInnerLen)
	}
	zstdData := payload[InnerLenSize:]
	dst, err := zstdDec.DecodeAll(zstdData, make([]byte, 0, innerLen))
	if err != nil {
		return nil, fmt.Errorf("zstd uncompress: %w", err)
	}
	if len(dst) != innerLen {
		return nil, fmt.Errorf("zstd uncompress size mismatch: got %d want %d", len(dst), innerLen)
	}
	return dst, nil
}
