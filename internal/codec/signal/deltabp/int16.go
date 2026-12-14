package deltabp

import (
	"encoding/binary"
	"fmt"
	"math/bits"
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
	// The OR has the same highest set bit as the largest magnitude.
	var combined uint64
	for i := 1; i < len(samples); i++ {
		delta := int64(samples[i]) - int64(samples[i-1])
		if delta < 0 {
			delta = -delta
		}
		combined |= uint64(delta)
	}
	width := uint(bits.Len64(combined))
	if width != 0 {
		width++ // Sign bit.
	}
	return width
}

func deltaBlobSize(sampleCount, headerSize int, width uint) int {
	return headerSize + int((uint64(width)*uint64(sampleCount-1)+7)/8)
}

// appendDelta packs the little-endian delta stream into its final buffer.
func appendDelta[T ~int16 | ~int32](out []byte, samples []T, headerSize int, width uint) []byte {
	offset := len(out)
	out = append(out, make([]byte, deltaBlobSize(len(samples), headerSize, width))...)
	header := out[offset : offset+headerSize]
	if headerSize == 3 {
		binary.LittleEndian.PutUint16(header, uint16(samples[0]))
	} else {
		binary.LittleEndian.PutUint32(header, uint32(samples[0]))
	}
	header[headerSize-1] = byte(width)
	if width == 0 {
		return out
	}

	packed := out[offset+headerSize:]
	mask := (uint64(1) << width) - 1
	var word uint64
	var used uint
	writeOffset := 0
	for i := 1; i < len(samples); i++ {
		delta := uint64(int64(samples[i])-int64(samples[i-1])) & mask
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

	firstValue := int16(binary.LittleEndian.Uint16(data[0:2]))
	bitWidth := data[2]

	result := make([]int16, numSamples)
	result[0] = firstValue

	if numSamples == 1 {
		return result, nil
	}

	numDeltas := numSamples - 1
	packedData := data[3:]

	if bitWidth == 0 {
		// All deltas are 0
		for i := 1; i < numSamples; i++ {
			result[i] = result[i-1]
		}
		return result, nil
	}

	// Read deltas
	var bitOffset uint64
	for i := 0; i < numDeltas; i++ {
		byteOffset := bitOffset / 8
		bitInByte := bitOffset % 8

		var encoded uint32
		var bitsRead uint8

		for bitsRead < bitWidth {
			if int(byteOffset) >= len(packedData) {
				return nil, fmt.Errorf("packed data exhausted at delta %d", i)
			}

			availBits := 8 - uint8(bitInByte)
			readBits := bitWidth - bitsRead
			if readBits > availBits {
				readBits = availBits
			}

			mask := uint32(1<<readBits - 1)
			valuePart := uint32(packedData[byteOffset]>>uint8(bitInByte)) & mask
			encoded |= valuePart << bitsRead

			bitsRead += readBits
			byteOffset++
			bitInByte = 0
		}

		// Decode signed value
		var delta int32
		if bitWidth == 32 {
			delta = int32(encoded)
		} else {
			// Sign extend
			signBit := uint32(1) << (bitWidth - 1)
			if encoded&signBit != 0 {
				// Negative: extend sign bits
				delta = int32(encoded | (^uint32(0) << bitWidth))
			} else {
				delta = int32(encoded)
			}
		}

		result[i+1] = int16(int32(result[i]) + delta)
		bitOffset += uint64(bitWidth)
	}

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
	max := MaxDelta(samples)
	if max == 0 {
		return 0
	}
	unsignedBits := uint8(bits.Len32(uint32(max)))
	bw := unsignedBits + 1 // +1 for sign
	if bw > 32 {
		bw = 32
	}
	return bw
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
