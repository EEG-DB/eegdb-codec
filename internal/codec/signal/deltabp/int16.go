package deltabp

import (
	"encoding/binary"
	"fmt"
	"math/bits"

	"github.com/EEG-DB/eegdb-codec/internal/codec/simd"
)

// DeltaBitPackCompress 对 int16 做差分后按统一 bit-width 打包。
// 格式：[FirstValue:2B][BitWidth:1B][PackedBytes…]
func DeltaBitPackCompress(samples []int16) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty samples")
	}
	return appendDelta(nil, samples, 3, deltaWidth(samples)), nil
}

func deltaWidth[T ~int16 | ~int32](samples []T) uint {
	combined, _ := deltaStats(samples)
	return uint(bits.Len64(combined))
}

func deltaStats[T ~int16 | ~int32](samples []T) (combined, raw uint64) {
	switch x := any(samples).(type) {
	case []int16:
		if z, r, ok := simd.Stats16(x); ok {
			return z, r
		}
	case []int32:
		if z, r, ok := simd.Stats32(x); ok {
			return z, r
		}
	}
	// ZigZag's bit length is exactly the minimum two's-complement width.
	// Use it only for planning. appendDelta still writes signed low bits.
	for i := 1; i < len(samples); i++ {
		delta := int64(samples[i]) - int64(samples[i-1])
		combined |= uint64(delta<<1 ^ delta>>63)
		raw |= uint64(delta)
	}
	return combined, raw
}

func deltaBlobSize(sampleCount, headerSize int, width uint) int {
	return headerSize + int((uint64(width)*uint64(sampleCount-1)+7)/8)
}

// appendDelta packs the little-endian delta stream into its final buffer.
func appendDelta[T ~int16 | ~int32](out []byte, samples []T, headerSize int, width uint) []byte {
	return appendDeltaSegment(out, samples, headerSize, deltaLayout{width: byte(width)})
}

// The seed is stored unchanged, so a common nonzero offset in the low
// bits is lossless too. Only the differenced stream is shifted.
type deltaLayout struct{ width, shift byte }

const shiftedDelta = 0x80

func segmentLayout[T ~int16 | ~int32](samples []T) deltaLayout {
	combined, raw := deltaStats(samples)
	return layoutFromStats(len(samples), combined, raw)
}

func layoutFromStats(n int, combined, raw uint64) deltaLayout {
	width := bits.Len64(combined)
	if raw != 0 && raw&1 == 0 {
		shift := bits.TrailingZeros64(raw)
		if deltaBlobSize(n, 1, uint(width-shift)) < deltaBlobSize(n, 0, uint(width)) {
			return deltaLayout{byte(width - shift), byte(shift)}
		}
	}
	return deltaLayout{width: byte(width)}
}

func (layout deltaLayout) size(n, header int) int {
	if layout.shift != 0 {
		header++
	}
	return deltaBlobSize(n, header, uint(layout.width))
}

func appendDeltaSegment[T ~int16 | ~int32](out []byte, samples []T, headerSize int, layout deltaLayout) []byte {
	width := uint(layout.width)
	offset := len(out)
	out = append(out, make([]byte, layout.size(len(samples), headerSize))...)
	header := out[offset : offset+headerSize]
	if headerSize == 3 {
		binary.LittleEndian.PutUint16(header, uint16(samples[0]))
	} else {
		binary.LittleEndian.PutUint32(header, uint32(samples[0]))
	}
	header[headerSize-1] = byte(width)
	if layout.shift != 0 {
		header[headerSize-1] |= shiftedDelta
		out[offset+headerSize] = layout.shift
		headerSize++
	}
	if width == 0 {
		return out
	}

	packed := out[offset+headerSize:]
	if v, ok := any(samples).([]int16); ok && layout.shift == 0 && simd.Pack16(packed, v, width) {
		return out
	}
	mask := (uint64(1) << width) - 1
	var word uint64
	var used uint
	writeOffset := 0
	for i := 1; i < len(samples); i++ {
		delta := (uint64(int64(samples[i])-int64(samples[i-1])) >> layout.shift) & mask
		word |= delta << used
		used += width
		if used >= 64 {
			binary.LittleEndian.PutUint64(packed[writeOffset:], word)
			writeOffset += 8
			used -= 64
			word = delta >> (width - used)
		}
	}
	for ; writeOffset < len(packed); writeOffset++ {
		packed[writeOffset] = byte(word)
		word >>= 8
	}
	return out
}

// DeltaBitPackDecompress decompresses data compressed by DeltaBitPackCompress.
func DeltaBitPackDecompress(data []byte, numSamples int) ([]int16, error) {
	if len(data) < 3 {
		return nil, fmt.Errorf("data too short: %d bytes", len(data))
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("invalid numSamples: %d", numSamples)
	}

	width := data[2]
	if width > 17 || (numSamples == 1 && width != 0) || (uint64(numSamples-1)*uint64(width)+7)/8 > uint64(len(data)-3) {
		return nil, fmt.Errorf("invalid packed delta width or length")
	}
	result := make([]int16, numSamples)
	unpackWindow(result, data[3:], int16(binary.LittleEndian.Uint16(data)), width, 0, 0)
	return result, nil
}

// CompressRatio returns compression ratio (uncompressed / compressed)
func CompressRatio(compressed []byte, numSamples int) float64 {
	uncompressed := float64(numSamples * 2) // int16 = 2 bytes
	compressedSize := float64(len(compressed))
	return uncompressed / compressedSize
}

// MaxDelta returns the maximum absolute delta in samples (for diagnostics)
func MaxDelta(samples []int16) int32 {
	if len(samples) < 2 {
		return 0
	}
	max := int32(0)
	for i := 1; i < len(samples); i++ {
		d := int32(samples[i]) - int32(samples[i-1])
		if d < 0 {
			d = -d
		}
		if d > max {
			max = d
		}
	}
	return max
}

// BestBitWidth calculates optimal bit width for given deltas
func BestBitWidth(samples []int16) uint8 {
	return uint8(deltaWidth(samples))
}

// WorstCaseSize returns the maximum compressed size for given samples
func WorstCaseSize(numSamples int) int {
	// FirstValue(2) + BitWidth(1) + packed data
	// Worst case: 32 bits per delta
	return 3 + (numSamples-1)*4
}

// IsWorthCompressing checks if compression would save space
func IsWorthCompressing(samples []int16) bool {
	if len(samples) < 2 {
		return false
	}
	bw := BestBitWidth(samples)
	if bw >= 16 {
		return false // No savings possible
	}
	// Estimate compressed size
	totalBits := uint64(bw) * uint64(len(samples)-1)
	packedLen := int((totalBits + 7) / 8)
	estimatedSize := 3 + packedLen
	return estimatedSize < len(samples)*2
}
