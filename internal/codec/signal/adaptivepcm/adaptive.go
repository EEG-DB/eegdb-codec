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
	var encoder rice.Encoder
	return encodeFrames(samples, frameSize, magic16, 2, 17, encoder.EncodeInt16IfSmaller, deltabp.DeltaBitPackCompress)
}

// EncodeInt32 encodes int24-domain samples carried in int32.
func EncodeInt32(samples []int32, frameSize int) ([]byte, error) {
	var encoder rice.Encoder
	return encodeFrames(samples, frameSize, magic24, 4, 25, encoder.EncodeIfSmaller, deltabp.DeltaBitPackCompressInt32)
}

func encodeFrames[T ~int16 | ~int32](samples []T, frameSize int, magic string, sampleBytes, maxWidth int, encodeRice func([]T, int) ([]byte, error), encodeDelta func([]T) ([]byte, error)) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("adaptive pcm: empty samples")
	}
	frameSize = normalizedFrameSize(frameSize)
	out := newContainer(magic, len(samples), (len(samples)+frameSize-1)/frameSize)
	for start := 0; start < len(samples); start += frameSize {
		end := min(start+frameSize, len(samples))
		part := samples[start:end]
		deltaBytes := deltaFrameSize(part, sampleBytes)
		patch := analyzePatched(part, maxWidth)
		limit := deltaBytes
		if patch.size < deltaBytes {
			limit = patch.size + 1 // Rice wins a tie with patched, Delta wins a tie with Rice.
		}
		payload, err := encodeRice(part, limit)
		if err != nil {
			return nil, err
		}
		kind := frameRice
		if payload == nil {
			if patch.size < deltaBytes {
				kind = framePatched
				payload = encodePatched(part, patch)
			} else {
				kind = frameDelta
				payload, err = encodeDelta(part)
				if err != nil {
					return nil, err
				}
			}
		}
		out = appendFrame(out, frameCandidate{kind: kind, payload: payload}, len(part))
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
	case frameWavelet, frameAdaptive:
		if !is16 {
			return nil, fmt.Errorf("adaptive pcm: INT16 only")
		}
		return decodeArchive(payload, kind, count)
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

type patchedPlan struct {
	width      int
	exceptions int
	size       int
}

func analyzePatched[T ~int16 | ~int32](samples []T, maxWidth int) patchedPlan {
	deltas := len(samples) - 1
	var widthCounts [27]int
	for index := 1; index < len(samples); index++ {
		delta := int64(samples[index]) - int64(samples[index-1])
		if delta < -1<<31 || delta > 1<<31-1 {
			return patchedPlan{size: int(^uint(0) >> 1)}
		}
		widthCounts[min(signedWidth(delta), maxWidth+1)]++
	}
	best := patchedPlan{size: int(^uint(0) >> 1)}
	exceptions := deltas
	for width := 0; width <= maxWidth; width++ {
		exceptions -= widthCounts[width]
		cost := 8 + (deltas*width+7)/8 + exceptions*6
		// Prefer the original full-width representation on a tie.
		if cost < best.size || (width == maxWidth && exceptions == 0 && cost == best.size) {
			best = patchedPlan{width: width, exceptions: exceptions, size: cost}
		}
	}
	return best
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
func encodePatched[T ~int16 | ~int32](samples []T, plan patchedPlan) []byte {
	out := make([]byte, plan.size)
	binary.LittleEndian.PutUint32(out[:4], uint32(samples[0]))
	out[4] = byte(plan.width)
	binary.LittleEndian.PutUint16(out[6:8], uint16(plan.exceptions))
	packedLen := ((len(samples)-1)*plan.width + 7) / 8
	packed, exceptionOffset, bitOffset := out[8:8+packedLen], 8+packedLen, 0
	for i := 1; i < len(samples); i++ {
		delta := int64(samples[i]) - int64(samples[i-1])
		if fitsSigned(delta, plan.width) {
			writeBits(packed, bitOffset, plan.width, uint64(delta))
		} else {
			binary.LittleEndian.PutUint16(out[exceptionOffset:exceptionOffset+2], uint16(i-1))
			binary.LittleEndian.PutUint32(out[exceptionOffset+2:exceptionOffset+6], uint32(int32(delta)))
			exceptionOffset += 6
		}
		bitOffset += plan.width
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
func int16ToInt32(values []int16) []int32 {
	out := make([]int32, len(values))
	for i, value := range values {
		out[i] = int32(value)
	}
	return out
}
