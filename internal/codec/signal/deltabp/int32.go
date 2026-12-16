package deltabp

import (
	"encoding/binary"
	"fmt"
)

// DeltaBitPackCompressInt32 compresses int32 samples using delta + bit-packing.
// Format: [FirstValue: 4 bytes][BitWidth: 1 byte][PackedBytes: N bytes]
func DeltaBitPackCompressInt32(samples []int32) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty samples")
	}
	return appendDelta(nil, samples, 5, deltaWidth(samples)), nil
}

// DeltaBitPackDecompressInt32 decompresses data from DeltaBitPackCompressInt32.
func DeltaBitPackDecompressInt32(data []byte, numSamples int) ([]int32, error) {
	if len(data) < 5 {
		return nil, fmt.Errorf("data too short: %d bytes", len(data))
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("invalid numSamples: %d", numSamples)
	}

	width := data[4]
	if width > 33 || (numSamples == 1 && width != 0) || (uint64(numSamples-1)*uint64(width)+7)/8 > uint64(len(data)-5) {
		return nil, fmt.Errorf("invalid packed delta width or length")
	}
	result := make([]int32, numSamples)
	unpackWindow(result, data[5:], int32(binary.LittleEndian.Uint32(data)), width, 0, 0)
	return result, nil
}

// MaxDeltaInt32 returns the maximum absolute delta in int32 samples.
func MaxDeltaInt32(samples []int32) int64 {
	if len(samples) < 2 {
		return 0
	}
	max := int64(0)
	for i := 1; i < len(samples); i++ {
		d := int64(samples[i]) - int64(samples[i-1])
		if d < 0 {
			d = -d
		}
		if d > max {
			max = d
		}
	}
	return max
}

// BestBitWidthInt32 calculates optimal bit width for int32 deltas.
func BestBitWidthInt32(samples []int32) uint8 {
	return uint8(deltaWidth(samples))
}

// IsWorthCompressingInt32 checks if int32 delta-bitpack would save space vs raw storage.
// rawBytesPerSample is the uncompressed wire size per sample (3 for int24, 4 for int32).
func IsWorthCompressingInt32(samples []int32, rawBytesPerSample int) bool {
	if len(samples) < 2 || rawBytesPerSample <= 0 {
		return false
	}
	bw := BestBitWidthInt32(samples)
	if bw >= 32 {
		return false
	}
	totalBits := uint64(bw) * uint64(len(samples)-1)
	packedLen := int((totalBits + 7) / 8)
	estimatedSize := 5 + packedLen
	return estimatedSize < len(samples)*rawBytesPerSample
}
