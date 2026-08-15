package block

import (
	"encoding/binary"
	"fmt"
	"sync"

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
		// Best is an online selector, so Zstd's default level is the useful
		// throughput/ratio candidate. SpeedBestCompression made periodic audits
		// dominate import time while rarely changing the selected algorithm.
		zstdEnc, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
		if err != nil {
			panic(fmt.Sprintf("zstd encoder: %v", err))
		}
		zstdDec, err = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(MaxInnerSize))
		if err != nil {
			panic(fmt.Sprintf("zstd decoder: %v", err))
		}
	})
}

// Wrap 对信号层 payload 施加二级块压缩。
// 返回的 algo 可能仍是原 signalAlgo（压缩无收益），或变为 LZ4/Zstd。
func Wrap(inner []byte, signalAlgo wire.Algo, blockCodec BlockCodec) ([]byte, wire.Algo, error) {
	switch blockCodec {
	case BlockCodecLZ4:
		return wrapLZ4(inner, signalAlgo)
	case BlockCodecZstd:
		return wrapZstd(inner, signalAlgo)
	case BlockCodecBest:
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
	buf := make([]byte, HeaderSize+lz4Bound)
	buf[0] = byte(signalAlgo)
	binary.LittleEndian.PutUint32(buf[1:HeaderSize], uint32(len(inner)))
	n, err := lz4.CompressBlock(inner, buf[HeaderSize:], nil)
	if err != nil {
		return nil, 0, fmt.Errorf("lz4 compress: %w", err)
	}
	out := append([]byte(nil), buf[:HeaderSize+n]...)
	if len(out) < len(inner) {
		return out, wire.AlgoLZ4, nil
	}
	return inner, signalAlgo, nil
}

func wrapZstd(inner []byte, signalAlgo wire.Algo) ([]byte, wire.Algo, error) {
	initZstd()
	compressed := zstdEnc.EncodeAll(inner, nil)
	out := make([]byte, HeaderSize+len(compressed))
	out[0] = byte(signalAlgo)
	binary.LittleEndian.PutUint32(out[1:HeaderSize], uint32(len(inner)))
	copy(out[HeaderSize:], compressed)
	if len(out) < len(inner) {
		return out, wire.AlgoZstd, nil
	}
	return inner, signalAlgo, nil
}

// Unwrap 去掉 LZ4/Zstd 块层，还原信号层 payload。
// maxInnerLen 限制解压后大小，防止恶意压缩炸弹。
func Unwrap(payload []byte, algo wire.Algo, maxInnerLen int) ([]byte, wire.Algo, error) {
	if maxInnerLen <= 0 || maxInnerLen > MaxInnerSize {
		maxInnerLen = MaxInnerSize
	}
	switch algo {
	case wire.AlgoLZ4:
		return lz4Unwrap(payload, maxInnerLen)
	case wire.AlgoZstd:
		return zstdUnwrap(payload, maxInnerLen)
	default:
		return nil, wire.AlgoNone, fmt.Errorf("unsupported block compression algo: %d", algo)
	}
}

func lz4Unwrap(payload []byte, maxInnerLen int) ([]byte, wire.Algo, error) {
	innerAlgo, innerLen, err := parseHeader(payload, maxInnerLen, "lz4")
	if err != nil {
		return nil, wire.AlgoNone, err
	}
	lz4Data := payload[HeaderSize:]
	dst := make([]byte, innerLen)
	n, err := lz4.UncompressBlock(lz4Data, dst)
	if err != nil {
		return nil, wire.AlgoNone, fmt.Errorf("lz4 uncompress: %w", err)
	}
	if n != innerLen {
		return nil, wire.AlgoNone, fmt.Errorf("lz4 uncompress size mismatch: got %d want %d", n, innerLen)
	}
	return dst, innerAlgo, nil
}

func zstdUnwrap(payload []byte, maxInnerLen int) ([]byte, wire.Algo, error) {
	initZstd()
	innerAlgo, innerLen, err := parseHeader(payload, maxInnerLen, "zstd")
	if err != nil {
		return nil, wire.AlgoNone, err
	}
	zstdData := payload[HeaderSize:]
	dst, err := zstdDec.DecodeAll(zstdData, make([]byte, 0, innerLen))
	if err != nil {
		return nil, wire.AlgoNone, fmt.Errorf("zstd uncompress: %w", err)
	}
	if len(dst) != innerLen {
		return nil, wire.AlgoNone, fmt.Errorf("zstd uncompress size mismatch: got %d want %d", len(dst), innerLen)
	}
	return dst, innerAlgo, nil
}

func parseHeader(payload []byte, maxInnerLen int, name string) (wire.Algo, int, error) {
	if len(payload) < HeaderSize {
		return wire.AlgoNone, 0, fmt.Errorf("%s payload too short: %d bytes", name, len(payload))
	}
	innerAlgo := wire.Algo(payload[0])
	if innerAlgo == wire.AlgoNone || innerAlgo == wire.AlgoLZ4 || innerAlgo == wire.AlgoZstd {
		return wire.AlgoNone, 0, fmt.Errorf("%s invalid inner algorithm: %d", name, innerAlgo)
	}
	innerLen := int(binary.LittleEndian.Uint32(payload[1:HeaderSize]))
	if innerLen <= 0 {
		return wire.AlgoNone, 0, fmt.Errorf("invalid %s inner length: %d", name, innerLen)
	}
	if innerLen > maxInnerLen {
		return wire.AlgoNone, 0, fmt.Errorf("%s inner length %d exceeds limit %d", name, innerLen, maxInnerLen)
	}
	return innerAlgo, innerLen, nil
}
