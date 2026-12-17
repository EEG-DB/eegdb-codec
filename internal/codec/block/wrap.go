package block

import (
	"encoding/binary"
	"fmt"
	"sync"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
)

var (
	zstdEnc      *zstd.Encoder
	zstdDec      *zstd.Decoder
	zstdBlockDec *zstd.Decoder
	zstdOnce     sync.Once
)

const (
	adaptiveExactLimit = 16 * 1024
	adaptiveProbeSize  = 4 * 1024
)

// Scratch buffers never escape to callers; compressed results retain compact
// backing storage. Bound retained capacity so rare large chunks do not pin memory.
const maxPooledCompressionSize = 1 << 20

type compressionScratch struct{ data []byte }

var compressionScratchPool = sync.Pool{New: func() any { return &compressionScratch{} }}

func acquireCompressionScratch(size int) *compressionScratch {
	scratch := compressionScratchPool.Get().(*compressionScratch)
	if cap(scratch.data) < size {
		scratch.data = make([]byte, size)
	} else {
		scratch.data = scratch.data[:size]
	}
	return scratch
}

func releaseCompressionScratch(scratch *compressionScratch) {
	if cap(scratch.data) > maxPooledCompressionSize {
		scratch.data = nil
	}
	compressionScratchPool.Put(scratch)
}

func initZstd() {
	zstdOnce.Do(func() {
		var err error
		// Adaptive selection is online, so Zstd's default level is the useful
		// throughput/ratio candidate. SpeedBestCompression made periodic audits
		// dominate import time while rarely changing the selected algorithm.
		zstdEnc, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault))
		if err != nil {
			panic(fmt.Sprintf("zstd encoder: %v", err))
		}
		zstdDec, err = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(MaxInnerSize))
		if err != nil {
			panic(err)
		}
		zstdBlockDec, err = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(MaxInnerSize), zstd.WithDecodeAllCapLimit(true))
		if err != nil {
			panic(fmt.Sprintf("zstd decoder: %v", err))
		}
	})
}

// Wrap 对信号层 payload 施加二级块压缩。
// 返回的 algo 可能仍是原 signalAlgo（压缩无收益），或变为 LZ4/Zstd。
func Wrap(inner []byte, signalAlgo wire.Algo, blockCodec BlockCodec) ([]byte, wire.Algo, error) {
	if len(inner) > MaxInnerSize {
		return nil, 0, fmt.Errorf("inner payload exceeds %d bytes", MaxInnerSize)
	}
	switch blockCodec {
	case BlockCodecLZ4:
		return wrapLZ4(inner, signalAlgo)
	case BlockCodecZstd:
		return wrapZstd(inner, signalAlgo)
	case BlockCodecFast:
		return wrapLZ4(inner, signalAlgo)
	case BlockCodecBalanced, BlockCodecSmallest:
		return wrapAdaptive(inner, signalAlgo)
	default:
		return inner, signalAlgo, nil
	}
}

func wrapAdaptive(inner []byte, signalAlgo wire.Algo) ([]byte, wire.Algo, error) {
	// Probes only need lengths. Exact trials need an owned copy of the winner.
	probe := inner
	if len(inner) > adaptiveExactLimit {
		probe = adaptiveBlockProbe(inner)
	}
	lz, _ := trialLZ4(probe, signalAlgo)
	z := trialZstd(probe, signalAlgo)
	useZstd := lz == nil || len(z.data) < len(lz.data)
	if len(inner) > adaptiveExactLimit {
		if lz != nil {
			releaseCompressionScratch(lz)
		}
		releaseCompressionScratch(z)
		if useZstd {
			return wrapZstd(inner, signalAlgo)
		}
		return wrapLZ4(inner, signalAlgo)
	}
	if useZstd {
		if lz != nil {
			releaseCompressionScratch(lz)
		}
		return finishTrial(inner, signalAlgo, z, wire.AlgoZstd)
	}
	releaseCompressionScratch(z)
	return finishTrial(inner, signalAlgo, lz, wire.AlgoLZ4)
}

func adaptiveBlockProbe(inner []byte) []byte {
	if len(inner) <= adaptiveProbeSize {
		return inner
	}
	probe := make([]byte, 0, adaptiveProbeSize)
	firstSize := adaptiveProbeSize / 3
	middleSize := adaptiveProbeSize / 3
	lastSize := adaptiveProbeSize - firstSize - middleSize
	middleStart := (len(inner) - middleSize) / 2
	probe = append(probe, inner[:firstSize]...)
	probe = append(probe, inner[middleStart:middleStart+middleSize]...)
	probe = append(probe, inner[len(inner)-lastSize:]...)
	return probe
}

// Copy only a winning payload. The pooled buffers cannot escape to the caller.
func finishTrial(inner []byte, signalAlgo wire.Algo, trial *compressionScratch, algo wire.Algo) ([]byte, wire.Algo, error) {
	if trial == nil {
		return inner, signalAlgo, nil
	}
	defer releaseCompressionScratch(trial)
	if len(trial.data) >= len(inner) {
		return inner, signalAlgo, nil
	}
	return append([]byte(nil), trial.data...), algo, nil
}

func wrapLZ4(inner []byte, signalAlgo wire.Algo) ([]byte, wire.Algo, error) {
	scratch, err := trialLZ4(inner, signalAlgo)
	if err != nil {
		return nil, 0, err
	}
	return finishTrial(inner, signalAlgo, scratch, wire.AlgoLZ4)
}

func trialLZ4(inner []byte, signalAlgo wire.Algo) (*compressionScratch, error) {
	scratch := acquireCompressionScratch(HeaderSize + lz4.CompressBlockBound(len(inner)))
	buf := scratch.data
	buf[0] = byte(signalAlgo)
	binary.LittleEndian.PutUint32(buf[1:HeaderSize], uint32(len(inner)))
	n, err := lz4.CompressBlock(inner, buf[HeaderSize:], nil)
	if err != nil || n == 0 {
		releaseCompressionScratch(scratch)
		if err != nil {
			return nil, fmt.Errorf("lz4 compress: %w", err)
		}
		return nil, nil
	}
	scratch.data = buf[:HeaderSize+n]
	return scratch, nil
}

func wrapZstd(inner []byte, signalAlgo wire.Algo) ([]byte, wire.Algo, error) {
	return finishTrial(inner, signalAlgo, trialZstd(inner, signalAlgo), wire.AlgoZstd)
}

func trialZstd(inner []byte, signalAlgo wire.Algo) *compressionScratch {
	initZstd()
	scratch := acquireCompressionScratch(HeaderSize + zstdEnc.MaxEncodedSize(len(inner)))
	scratch.data[0] = byte(signalAlgo)
	binary.LittleEndian.PutUint32(scratch.data[1:HeaderSize], uint32(len(inner)))
	scratch.data = zstdEnc.EncodeAll(inner, scratch.data[:HeaderSize])
	return scratch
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
	dst, err := zstdBlockDec.DecodeAll(zstdData, make([]byte, 0, innerLen))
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
