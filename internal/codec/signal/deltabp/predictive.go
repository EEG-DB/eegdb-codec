package deltabp

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

const (
	predictiveMagic   = "EDP2"
	predictiveVersion = 1
	predictPrevious   = 1
	predictLinear     = 2
	predictiveHdrSize = 10 // magic + version + sample width + segment count
)

const (
	PredictPrevious = predictPrevious
	PredictLinear   = predictLinear
)

// EncodePredictiveSegmentedInt16 chooses first- or second-order prediction for
// every independently decodable segment and bit-packs the signed residuals.
func EncodePredictiveSegmentedInt16(samples []int16, segmentSize int) ([]byte, error) {
	values := make([]int64, len(samples))
	for i, v := range samples {
		values[i] = int64(v)
	}
	return encodePredictiveSegmented(values, 16, segmentSize)
}

// EncodePredictiveSegmentedInt32 is the int32-hosted INT24 equivalent.
func EncodePredictiveSegmentedInt32(samples []int32, segmentSize int) ([]byte, error) {
	values := make([]int64, len(samples))
	for i, v := range samples {
		values[i] = int64(v)
	}
	return encodePredictiveSegmented(values, 32, segmentSize)
}

func encodePredictiveSegmented(samples []int64, sampleBits uint8, segmentSize int) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty predictive bitpack samples")
	}
	if segmentSize <= 1 {
		segmentSize = 250
	}
	segmentCount := (len(samples) + segmentSize - 1) / segmentSize
	out := make([]byte, predictiveHdrSize)
	copy(out[:4], predictiveMagic)
	out[4], out[5] = predictiveVersion, sampleBits
	binary.LittleEndian.PutUint32(out[6:10], uint32(segmentCount))
	for start := 0; start < len(samples); start += segmentSize {
		end := start + segmentSize
		if end > len(samples) {
			end = len(samples)
		}
		blob := encodePredictiveSegment(samples[start:end], sampleBits)
		var hdr [8]byte
		binary.LittleEndian.PutUint32(hdr[0:4], uint32(end-start))
		binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(blob)))
		out = append(out, hdr[:]...)
		out = append(out, blob...)
	}
	return out, nil
}

func encodePredictiveSegment(samples []int64, sampleBits uint8) []byte {
	predictor := uint8(predictPrevious)
	previousWidth := predictiveResidualWidth(samples, predictPrevious)
	linearWidth := predictiveResidualWidth(samples, predictLinear)
	previousSize := predictiveSegmentSize(len(samples), sampleBits, predictPrevious, previousWidth)
	linearSize := predictiveSegmentSize(len(samples), sampleBits, predictLinear, linearWidth)
	width := previousWidth
	if linearSize < previousSize {
		predictor, width = predictLinear, linearWidth
	}

	seedCount := predictorSeedCount(predictor, len(samples))
	seedBytes := int(sampleBits / 8)
	residualCount := len(samples) - seedCount
	packedLen := int((uint64(width)*uint64(residualCount) + 7) / 8)
	out := make([]byte, 2+seedCount*seedBytes+packedLen)
	out[0], out[1] = predictor, width
	for i := 0; i < seedCount; i++ {
		putSignedSample(out[2+i*seedBytes:], samples[i], sampleBits)
	}
	packed := out[2+seedCount*seedBytes:]
	var bitOffset uint64
	for i := seedCount; i < len(samples); i++ {
		residual := samples[i] - predictiveValue(samples, i, predictor)
		writeSignedBits(packed, bitOffset, uint64(residual), width)
		bitOffset += uint64(width)
	}
	return out
}

func predictiveSegmentSize(n int, sampleBits, predictor, width uint8) int {
	seeds := predictorSeedCount(predictor, n)
	residuals := n - seeds
	return 2 + seeds*int(sampleBits/8) + int((uint64(width)*uint64(residuals)+7)/8)
}

func predictorSeedCount(predictor uint8, n int) int {
	seeds := 1
	if predictor == predictLinear {
		seeds = 2
	}
	if seeds > n {
		return n
	}
	return seeds
}

func predictiveResidualWidth(samples []int64, predictor uint8) uint8 {
	start := predictorSeedCount(predictor, len(samples))
	var maxAbs uint64
	for i := start; i < len(samples); i++ {
		residual := samples[i] - predictiveValue(samples, i, predictor)
		magnitude := absInt64(residual)
		if magnitude > maxAbs {
			maxAbs = magnitude
		}
	}
	if maxAbs == 0 {
		return 0
	}
	width := bits.Len64(maxAbs) + 1
	if width > 64 {
		return 64
	}
	return uint8(width)
}

func predictiveValue(samples []int64, i int, predictor uint8) int64 {
	if predictor == predictLinear && i > 1 {
		return 2*samples[i-1] - samples[i-2]
	}
	return samples[i-1]
}

func absInt64(v int64) uint64 {
	if v < 0 {
		return uint64(-(v + 1)) + 1
	}
	return uint64(v)
}

func putSignedSample(dst []byte, value int64, sampleBits uint8) {
	if sampleBits == 16 {
		binary.LittleEndian.PutUint16(dst, uint16(int16(value)))
		return
	}
	binary.LittleEndian.PutUint32(dst, uint32(int32(value)))
}

func writeSignedBits(dst []byte, bitOffset uint64, value uint64, width uint8) {
	for written := uint8(0); written < width; {
		byteOffset := bitOffset / 8
		bitInByte := uint8(bitOffset % 8)
		count := width - written
		if room := 8 - bitInByte; count > room {
			count = room
		}
		mask := uint64(1<<count) - 1
		dst[byteOffset] |= byte(((value >> written) & mask) << bitInByte)
		written += count
		bitOffset += uint64(count)
	}
}

func isPredictivePayload(data []byte) bool {
	return len(data) >= predictiveHdrSize && string(data[:4]) == predictiveMagic
}

func decodePredictiveInt16Range(data []byte, numSamples, start, end int) ([]int16, error) {
	values, err := decodePredictiveRange(data, numSamples, start, end, 16)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(values))
	for i, v := range values {
		out[i] = int16(v)
	}
	return out, nil
}

func decodePredictiveInt32Range(data []byte, numSamples, start, end int) ([]int32, error) {
	values, err := decodePredictiveRange(data, numSamples, start, end, 32)
	if err != nil {
		return nil, err
	}
	out := make([]int32, len(values))
	for i, v := range values {
		out[i] = int32(v)
	}
	return out, nil
}

func decodePredictiveRange(data []byte, numSamples, start, end int, sampleBits uint8) ([]int64, error) {
	if len(data) < predictiveHdrSize || data[4] != predictiveVersion || data[5] != sampleBits {
		return nil, fmt.Errorf("invalid predictive bitpack header")
	}
	segCount := int(binary.LittleEndian.Uint32(data[6:10]))
	if segCount <= 0 || segCount > numSamples {
		return nil, fmt.Errorf("invalid predictive segment count %d", segCount)
	}
	off, pos := predictiveHdrSize, 0
	out := make([]int64, 0, end-start)
	for segIndex := 0; segIndex < segCount; segIndex++ {
		if off+8 > len(data) {
			return nil, fmt.Errorf("predictive segment %d header truncated", segIndex)
		}
		n := int(binary.LittleEndian.Uint32(data[off : off+4]))
		blobLen := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
		off += 8
		if n <= 0 || n > numSamples-pos || blobLen <= 0 || blobLen > len(data)-off {
			return nil, fmt.Errorf("predictive segment %d invalid span", segIndex)
		}
		segStart, segEnd := pos, pos+n
		if segEnd > start && segStart < end {
			values, err := decodePredictiveSegment(data[off:off+blobLen], n, sampleBits)
			if err != nil {
				return nil, fmt.Errorf("predictive segment %d: %w", segIndex, err)
			}
			lo, hi := 0, n
			if start > segStart {
				lo = start - segStart
			}
			if end < segEnd {
				hi = end - segStart
			}
			out = append(out, values[lo:hi]...)
		}
		off += blobLen
		pos = segEnd
	}
	if pos != numSamples || off != len(data) || len(out) != end-start {
		return nil, fmt.Errorf("predictive payload sample/span mismatch")
	}
	return out, nil
}

func decodePredictiveSegment(blob []byte, n int, sampleBits uint8) ([]int64, error) {
	if len(blob) < 2 || n <= 0 {
		return nil, fmt.Errorf("predictive segment too short")
	}
	predictor, width := blob[0], blob[1]
	if predictor != predictPrevious && predictor != predictLinear || width > 64 {
		return nil, fmt.Errorf("invalid predictor %d or width %d", predictor, width)
	}
	seedCount := predictorSeedCount(predictor, n)
	seedBytes := int(sampleBits / 8)
	packedOffset := 2 + seedCount*seedBytes
	packedLen := int((uint64(width)*uint64(n-seedCount) + 7) / 8)
	if packedOffset+packedLen != len(blob) {
		return nil, fmt.Errorf("predictive segment size mismatch")
	}
	values := make([]int64, n)
	for i := 0; i < seedCount; i++ {
		seed := blob[2+i*seedBytes:]
		if sampleBits == 16 {
			values[i] = int64(int16(binary.LittleEndian.Uint16(seed)))
		} else {
			values[i] = int64(int32(binary.LittleEndian.Uint32(seed)))
		}
	}
	packed := blob[packedOffset:]
	var bitOffset uint64
	for i := seedCount; i < n; i++ {
		encoded := readSignedBits(packed, bitOffset, width)
		residual := signExtend(encoded, width)
		values[i] = predictiveValue(values, i, predictor) + residual
		bitOffset += uint64(width)
	}
	return values, nil
}

func readSignedBits(src []byte, bitOffset uint64, width uint8) uint64 {
	var value uint64
	for read := uint8(0); read < width; {
		byteOffset := bitOffset / 8
		bitInByte := uint8(bitOffset % 8)
		count := width - read
		if room := 8 - bitInByte; count > room {
			count = room
		}
		mask := uint64(1<<count) - 1
		value |= (uint64(src[byteOffset]) >> bitInByte & mask) << read
		read += count
		bitOffset += uint64(count)
	}
	return value
}

func signExtend(value uint64, width uint8) int64 {
	if width == 0 {
		return 0
	}
	if width == 64 {
		return int64(value)
	}
	sign := uint64(1) << (width - 1)
	if value&sign != 0 {
		value |= ^uint64(0) << width
	}
	return int64(value)
}
