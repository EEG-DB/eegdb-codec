// Package adaptivepcm implements independently decodable PCM frames. Each
// frame selects the smallest of delta bit-pack, predictive Rice, and patched
// delta bit-pack so a short artifact does not determine a whole chunk's codec.
package adaptivepcm

import (
	"encoding/binary"
	"fmt"
	"math/bits"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
)

const (
	magic16         = "AP16"
	magic24         = "AP24"
	headerSize      = 12
	frameHeaderSize = 12
	frameDelta      = uint8(1)
	frameRice       = uint8(2)
	framePatched    = uint8(3)
	minFrameSamples = 256
	maxFrameSamples = 2048
)

type frameCandidate struct {
	kind    uint8
	payload []byte
}

func normalizedFrameSize(n int) int {
	if n < minFrameSamples {
		return minFrameSamples
	}
	if n > maxFrameSamples {
		return maxFrameSamples
	}
	return n
}

// EncodeInt16 encodes int16 samples as independently selectable frames.
func EncodeInt16(samples []int16, frameSize int) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("adaptive pcm: empty int16 samples")
	}
	frameSize = normalizedFrameSize(frameSize)
	out := newContainer(magic16, len(samples), (len(samples)+frameSize-1)/frameSize)
	for start := 0; start < len(samples); start += frameSize {
		end := min(start+frameSize, len(samples))
		part := samples[start:end]
		riceSize, err := rice.PredictiveRiceInt16Size(part)
		if err != nil {
			return nil, err
		}
		kind := smallestFrameKind(deltaFrameSize(part, 2), riceSize, patchedFrameSizeInt16(part, 17))
		best, err := encodeInt16Frame(part, kind)
		if err != nil {
			return nil, err
		}
		out = appendFrame(out, best, len(part))
	}
	return out, nil
}

// EncodeInt32 encodes int24-domain samples carried in int32.
func EncodeInt32(samples []int32, frameSize int) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("adaptive pcm: empty int32 samples")
	}
	frameSize = normalizedFrameSize(frameSize)
	out := newContainer(magic24, len(samples), (len(samples)+frameSize-1)/frameSize)
	for start := 0; start < len(samples); start += frameSize {
		end := min(start+frameSize, len(samples))
		part := samples[start:end]
		riceSize, err := rice.PredictiveRiceInt32Size(part)
		if err != nil {
			return nil, err
		}
		kind := smallestFrameKind(deltaFrameSize(part, 4), riceSize, patchedFrameSizeInt32(part, 25))
		best, err := encodeInt32Frame(part, kind)
		if err != nil {
			return nil, err
		}
		out = appendFrame(out, best, len(part))
	}
	return out, nil
}

func newContainer(magic string, samples, frames int) []byte {
	out := make([]byte, headerSize)
	copy(out[:4], magic)
	binary.LittleEndian.PutUint32(out[4:8], uint32(samples))
	binary.LittleEndian.PutUint32(out[8:12], uint32(frames))
	return out
}

func smallestFrameKind(deltaSize, riceSize, patchedSize int) byte {
	kind, size := byte(frameDelta), deltaSize
	if riceSize < size {
		kind, size = frameRice, riceSize
	}
	if patchedSize < size {
		kind = framePatched
	}
	return kind
}

func encodeInt16Frame(samples []int16, kind byte) (frameCandidate, error) {
	switch kind {
	case frameDelta:
		payload, err := deltabp.DeltaBitPackCompress(samples)
		return frameCandidate{kind: kind, payload: payload}, err
	case frameRice:
		payload, err := rice.EncodePredictiveRiceInt16(samples)
		return frameCandidate{kind: kind, payload: payload}, err
	default:
		values := make([]int32, len(samples))
		for index, value := range samples {
			values[index] = int32(value)
		}
		return frameCandidate{kind: framePatched, payload: encodePatched(values, 17)}, nil
	}
}

func encodeInt32Frame(samples []int32, kind byte) (frameCandidate, error) {
	switch kind {
	case frameDelta:
		payload, err := deltabp.DeltaBitPackCompressInt32(samples)
		return frameCandidate{kind: kind, payload: payload}, err
	case frameRice:
		payload, err := rice.EncodePredictiveRiceInt32(samples)
		return frameCandidate{kind: kind, payload: payload}, err
	default:
		return frameCandidate{kind: framePatched, payload: encodePatched(samples, 25)}, nil
	}
}

func appendFrame(out []byte, candidate frameCandidate, count int) []byte {
	header := make([]byte, frameHeaderSize)
	header[0] = candidate.kind
	binary.LittleEndian.PutUint32(header[4:8], uint32(count))
	binary.LittleEndian.PutUint32(header[8:12], uint32(len(candidate.payload)))
	out = append(out, header...)
	return append(out, candidate.payload...)
}

// DecodeInt16Range decodes only frames intersecting [start,end).
func DecodeInt16Range(payload []byte, numSamples, start, end int) ([]int16, error) {
	parts, err := decodeFrames(payload, magic16, numSamples, start, end, true)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(parts))
	for i, value := range parts {
		if value < -32768 || value > 32767 {
			return nil, fmt.Errorf("adaptive pcm: int16 overflow")
		}
		out[i] = int16(value)
	}
	return out, nil
}

// DecodeInt32Range decodes only frames intersecting [start,end).
func DecodeInt32Range(payload []byte, numSamples, start, end int) ([]int32, error) {
	return decodeFrames(payload, magic24, numSamples, start, end, false)
}

func decodeFrames(payload []byte, magic string, numSamples, start, end int, is16 bool) ([]int32, error) {
	if len(payload) < headerSize || string(payload[:4]) != magic {
		return nil, fmt.Errorf("adaptive pcm: invalid payload")
	}
	storedSamples := int(binary.LittleEndian.Uint32(payload[4:8]))
	frames := int(binary.LittleEndian.Uint32(payload[8:12]))
	if storedSamples != numSamples || start < 0 || end > numSamples || start > end || frames <= 0 {
		return nil, fmt.Errorf("adaptive pcm: invalid range or sample count")
	}
	out := make([]int32, 0, end-start)
	offset, position := headerSize, 0
	for frame := 0; frame < frames; frame++ {
		if offset+frameHeaderSize > len(payload) {
			return nil, fmt.Errorf("adaptive pcm: truncated frame header")
		}
		kind := payload[offset]
		count := int(binary.LittleEndian.Uint32(payload[offset+4 : offset+8]))
		size := int(binary.LittleEndian.Uint32(payload[offset+8 : offset+12]))
		offset += frameHeaderSize
		if count <= 0 || size <= 0 || offset+size > len(payload) {
			return nil, fmt.Errorf("adaptive pcm: invalid frame")
		}
		frameEnd := position + count
		if frameEnd > start && position < end {
			lo, hi := max(start-position, 0), min(end-position, count)
			values, err := decodeFrame(payload[offset:offset+size], kind, count, is16)
			if err != nil {
				return nil, err
			}
			out = append(out, values[lo:hi]...)
		}
		offset += size
		position = frameEnd
	}
	if position != numSamples || len(out) != end-start || offset != len(payload) {
		return nil, fmt.Errorf("adaptive pcm: frame/sample count mismatch")
	}
	return out, nil
}

func decodeFrame(payload []byte, kind uint8, count int, is16 bool) ([]int32, error) {
	switch kind {
	case frameDelta:
		if !is16 {
			return deltabp.DeltaBitPackDecompressInt32(payload, count)
		}
		values, err := deltabp.DeltaBitPackDecompress(payload, count)
		if err != nil {
			return nil, err
		}
		return int16ToInt32(values), nil
	case frameRice:
		if !is16 {
			return rice.DecodePredictiveRiceInt32Range(payload, count, 0, count)
		}
		values, err := rice.DecodePredictiveRiceInt16Range(payload, count, 0, count)
		if err != nil {
			return nil, err
		}
		return int16ToInt32(values), nil
	case framePatched:
		return decodePatched(payload, count)
	default:
		return nil, fmt.Errorf("adaptive pcm: unknown frame codec %d", kind)
	}
}

func int16ToInt32(values []int16) []int32 {
	out := make([]int32, len(values))
	for i, value := range values {
		out[i] = int32(value)
	}
	return out
}

func deltaFrameSize[T ~int16 | ~int32](samples []T, sampleBytes int) int {
	var maximum uint64
	for index := 1; index < len(samples); index++ {
		delta := int64(samples[index]) - int64(samples[index-1])
		if delta < 0 {
			delta = -delta
		}
		if uint64(delta) > maximum {
			maximum = uint64(delta)
		}
	}
	width := bits.Len64(maximum)
	if width > 0 {
		width++
	}
	return sampleBytes + 1 + (max(0, len(samples)-1)*width+7)/8
}

func patchedFrameSizeInt16(samples []int16, maxWidth int) int {
	return patchedFrameSize(len(samples), maxWidth, func(index int) int64 {
		return int64(samples[index]) - int64(samples[index-1])
	})
}

func patchedFrameSizeInt32(samples []int32, maxWidth int) int {
	return patchedFrameSize(len(samples), maxWidth, func(index int) int64 {
		return int64(samples[index]) - int64(samples[index-1])
	})
}

func patchedFrameSize(sampleCount, maxWidth int, deltaAt func(int) int64) int {
	_, _, bestCost := analyzePatched(sampleCount, maxWidth, deltaAt)
	return bestCost
}

func analyzePatched(sampleCount, maxWidth int, deltaAt func(int) int64) (bestWidth, bestExceptions, bestCost int) {
	deltas := max(0, sampleCount-1)
	widthCounts := make([]int, maxWidth+2)
	for index := 1; index < sampleCount; index++ {
		width := signedWidth(deltaAt(index))
		if width > maxWidth {
			width = maxWidth + 1
		}
		widthCounts[width]++
	}
	bestWidth = maxWidth
	bestCost = 8 + (deltas*maxWidth+7)/8
	exceptions := deltas
	for width := 0; width <= maxWidth; width++ {
		exceptions -= widthCounts[width]
		cost := 8 + (deltas*width+7)/8 + exceptions*6
		if cost < bestCost {
			bestWidth, bestExceptions, bestCost = width, exceptions, cost
		}
	}
	return bestWidth, bestExceptions, bestCost
}

func signedWidth(value int64) int {
	if value == 0 {
		return 0
	}
	if value > 0 {
		return bits.Len64(uint64(value)) + 1
	}
	return bits.Len64(uint64(^value)) + 1
}

// Patched bit-pack uses a small common width and stores sparse large deltas in
// an exception table. This prevents one spike from widening an entire frame.
func encodePatched(samples []int32, maxWidth int) []byte {
	deltas := make([]int64, len(samples)-1)
	for i := 1; i < len(samples); i++ {
		deltas[i-1] = int64(samples[i]) - int64(samples[i-1])
	}
	bestWidth, bestExceptions, bestCost := analyzePatched(len(samples), maxWidth, func(index int) int64 { return deltas[index-1] })
	out := make([]byte, bestCost)
	binary.LittleEndian.PutUint32(out[:4], uint32(samples[0]))
	out[4] = byte(bestWidth)
	binary.LittleEndian.PutUint16(out[6:8], uint16(bestExceptions))
	packedLen := (len(deltas)*bestWidth + 7) / 8
	packed, exceptionOffset, bitOffset := out[8:8+packedLen], 8+packedLen, 0
	for i, delta := range deltas {
		if fitsSigned(delta, bestWidth) {
			writeBits(packed, bitOffset, bestWidth, uint64(delta))
		} else {
			binary.LittleEndian.PutUint16(out[exceptionOffset:exceptionOffset+2], uint16(i))
			binary.LittleEndian.PutUint32(out[exceptionOffset+2:exceptionOffset+6], uint32(int32(delta)))
			exceptionOffset += 6
		}
		bitOffset += bestWidth
	}
	return out
}

func decodePatched(payload []byte, count int) ([]int32, error) {
	if len(payload) < 8 || count <= 0 {
		return nil, fmt.Errorf("patched bitpack: invalid payload")
	}
	width := int(payload[4])
	if width > 31 {
		return nil, fmt.Errorf("patched bitpack: invalid width")
	}
	exceptionCount := int(binary.LittleEndian.Uint16(payload[6:8]))
	packedLen := ((count-1)*width + 7) / 8
	if 8+packedLen+exceptionCount*6 != len(payload) {
		return nil, fmt.Errorf("patched bitpack: invalid size")
	}
	exceptions := make(map[int]int64, exceptionCount)
	offset := 8 + packedLen
	for i := 0; i < exceptionCount; i++ {
		position := int(binary.LittleEndian.Uint16(payload[offset : offset+2]))
		if position >= count-1 {
			return nil, fmt.Errorf("patched bitpack: invalid exception")
		}
		exceptions[position] = int64(int32(binary.LittleEndian.Uint32(payload[offset+2 : offset+6])))
		offset += 6
	}
	out := make([]int32, count)
	out[0] = int32(binary.LittleEndian.Uint32(payload[:4]))
	packed := payload[8 : 8+packedLen]
	for i := 0; i < count-1; i++ {
		delta, ok := exceptions[i]
		if !ok {
			delta = signExtend(readBits(packed, i*width, width), width)
		}
		next := int64(out[i]) + delta
		if next < -2147483648 || next > 2147483647 {
			return nil, fmt.Errorf("patched bitpack: overflow")
		}
		out[i+1] = int32(next)
	}
	return out, nil
}

func fitsSigned(value int64, width int) bool {
	if width == 0 {
		return value == 0
	}
	limit := int64(1) << (width - 1)
	return value >= -limit && value < limit
}

func writeBits(dst []byte, offset, width int, value uint64) {
	for bit := 0; bit < width; bit++ {
		if value&(uint64(1)<<bit) != 0 {
			position := offset + bit
			dst[position/8] |= 1 << uint(position%8)
		}
	}
}

func readBits(src []byte, offset, width int) uint64 {
	var value uint64
	for bit := 0; bit < width; bit++ {
		position := offset + bit
		if src[position/8]&(1<<uint(position%8)) != 0 {
			value |= uint64(1) << bit
		}
	}
	return value
}

func signExtend(value uint64, width int) int64 {
	if width == 0 {
		return 0
	}
	sign := uint64(1) << (width - 1)
	if value&sign != 0 {
		value |= ^((uint64(1) << width) - 1)
	}
	return int64(value)
}
