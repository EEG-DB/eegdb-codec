// Package adaptivepcm implements independently decodable PCM frames. Each
// frame selects the smallest of delta bit-pack, predictive Rice, and patched
// delta bit-pack so a short artifact does not determine a whole chunk's codec.
package adaptivepcm

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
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
		best, err := basicFrame(part, sampleBytes, maxWidth, encodeRice, encodeDelta, math.MaxInt)
		if err != nil {
			return nil, err
		}
		out = appendFrame(out, best, len(part))
	}
	return out, nil
}

// basicFrame uses one signed-width histogram for both Delta and patched
// Delta. Rice wins a tie with patched, Delta wins a tie with Rice.
func basicFrame[T ~int16 | ~int32](part []T, sampleBytes, maxWidth int, encodeRice func([]T, int) ([]byte, error), encodeDelta func([]T) ([]byte, error), limit int) (frameCandidate, error) {
	patch := analyzePatched(part, maxWidth)
	deltaBytes := patch.deltaSize(len(part), sampleBytes)
	riceLimit := min(limit, deltaBytes)
	if patch.size < deltaBytes {
		riceLimit = min(limit, patch.size+1)
	}
	// Sparse ERCE partitions can skip entire runs of zero residuals.
	if riceLimit > 12 {
		payload, err := encodeRice(part, riceLimit)
		if err != nil || payload != nil {
			return frameCandidate{kind: frameRice, payload: payload}, err
		}
	}
	if min(deltaBytes, patch.size) >= limit {
		return frameCandidate{}, nil
	}
	if patch.size < deltaBytes {
		return frameCandidate{kind: framePatched, payload: encodePatched(part, patch)}, nil
	}
	payload, err := encodeDelta(part)
	return frameCandidate{kind: frameDelta, payload: payload}, err
}

func newContainer(magic string, samples, frames int) []byte {
	return initContainer(nil, magic, samples, frames)
}

func initContainer(dst []byte, magic string, samples, frames int) []byte {
	out := append(dst[:0], make([]byte, headerSize)...)
	copy(out[:4], magic)
	binary.LittleEndian.PutUint32(out[4:8], uint32(samples))
	binary.LittleEndian.PutUint32(out[8:12], uint32(frames))
	return out
}

func appendFrame(out []byte, candidate frameCandidate, count int) []byte {
	out = appendFrameHeader(out, candidate.kind, count, len(candidate.payload))
	return append(out, candidate.payload...)
}

func appendFrameHeader(out []byte, kind uint8, count, size int) []byte {
	var header [frameHeaderSize]byte
	header[0] = kind
	binary.LittleEndian.PutUint32(header[4:8], uint32(count))
	binary.LittleEndian.PutUint32(header[8:12], uint32(size))
	return append(out, header[:]...)
}

// DecodeInt16Range decodes only frames intersecting [start,end).
func DecodeInt16Range(payload []byte, numSamples, start, end int) ([]int16, error) {
	return decodeFrames[int16](payload, magic16, numSamples, start, end)
}

// DecodeInt32Range decodes only frames intersecting [start,end).
func DecodeInt32Range(payload []byte, numSamples, start, end int) ([]int32, error) {
	return decodeFrames[int32](payload, magic24, numSamples, start, end)
}

func decodeFrames[T int16 | int32](payload []byte, magic string, numSamples, start, end int) ([]T, error) {
	if len(payload) < headerSize || string(payload[:4]) != magic {
		return nil, fmt.Errorf("adaptive pcm: invalid payload")
	}
	storedSamples := int(binary.LittleEndian.Uint32(payload[4:8]))
	frames := int(binary.LittleEndian.Uint32(payload[8:12]))
	if storedSamples != numSamples || start < 0 || end > numSamples || start > end || frames <= 0 || frames > (len(payload)-headerSize)/frameHeaderSize || numSamples > frames*maxFrameSamples {
		return nil, fmt.Errorf("adaptive pcm: invalid range or sample count")
	}
	out := make([]T, end-start)
	offset, position := headerSize, 0
	for frame := 0; frame < frames; frame++ {
		if offset+frameHeaderSize > len(payload) {
			return nil, fmt.Errorf("adaptive pcm: truncated frame header")
		}
		kind := payload[offset]
		count := int(binary.LittleEndian.Uint32(payload[offset+4 : offset+8]))
		size := int(binary.LittleEndian.Uint32(payload[offset+8 : offset+12]))
		offset += frameHeaderSize
		if count <= 0 || count > maxFrameSamples || count > numSamples-position || size <= 0 || size > len(payload)-offset {
			return nil, fmt.Errorf("adaptive pcm: invalid frame")
		}
		frameEnd := position + count
		if start < end && frameEnd > start && position < end {
			lo, hi := max(start-position, 0), min(end-position, count)
			dst := out[position+lo-start : position+hi-start]
			if err := decodeFrameInto(dst, payload[offset:offset+size], kind, count, lo); err != nil {
				return nil, err
			}
		}
		offset += size
		position = frameEnd
	}
	if position != numSamples || offset != len(payload) {
		return nil, fmt.Errorf("adaptive pcm: frame/sample count mismatch")
	}
	return out, nil
}

func decodeFrameInto[T int16 | int32](dst []T, payload []byte, kind uint8, count, lo int) error {
	switch kind {
	case frameDelta:
		return deltabp.DecodeFrameInto(dst, payload, count, lo)
	case frameRice:
		_, err := rice.DecodeRangeInto(dst, payload, count, lo, lo+len(dst))
		return err
	case framePatched:
		return decodePatchedInto(dst, payload, count, lo)
	case frameWavelet, frameAdaptive:
		out, ok := any(dst).([]int16)
		if !ok {
			return fmt.Errorf("adaptive pcm: INT16 only")
		}
		return decodeArchiveInto(out, payload, kind, count, lo)
	default:
		return fmt.Errorf("adaptive pcm: unknown frame codec %d", kind)
	}
}

func (p patchedPlan) deltaSize(count, sampleBytes int) int {
	return sampleBytes + 1 + ((count-1)*p.deltaWidth+7)/8
}

type patchedPlan struct {
	deltaWidth int
	width      int
	exceptions int
	size       int
}

func analyzePatched[T ~int16 | ~int32](samples []T, maxWidth int) patchedPlan {
	deltas := len(samples) - 1
	var widthCounts [27]int
	deltaWidth := 0
	for index := 1; index < len(samples); index++ {
		delta := int64(samples[index]) - int64(samples[index-1])
		width := signedWidth(delta)
		deltaWidth = max(deltaWidth, width)
		widthCounts[min(width, maxWidth+1)]++
	}
	best := patchedPlan{size: math.MaxInt, deltaWidth: deltaWidth}
	if deltaWidth > 32 {
		return best // Exception table entries are int32.
	}
	exceptions := deltas
	for width := 0; width <= maxWidth; width++ {
		exceptions -= widthCounts[width]
		cost := 8 + (deltas*width+7)/8 + exceptions*6
		// Prefer the original full-width representation on a tie.
		if cost < best.size || (width == maxWidth && exceptions == 0 && cost == best.size) {
			best.width, best.exceptions, best.size = width, exceptions, cost
		}
	}
	return best
}

func signedWidth(value int64) int {
	return bits.Len64(uint64(value<<1 ^ value>>63))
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

func decodePatchedInto[T int16 | int32](out []T, payload []byte, count, lo int) error {
	if len(payload) < 8 || count <= 0 {
		return fmt.Errorf("patched bitpack: invalid payload")
	}
	width := int(payload[4])
	if width > 31 {
		return fmt.Errorf("patched bitpack: invalid width")
	}
	exceptionCount := int(binary.LittleEndian.Uint16(payload[6:8]))
	packedLen := ((count-1)*width + 7) / 8
	if 8+packedLen+exceptionCount*6 != len(payload) {
		return fmt.Errorf("patched bitpack: invalid size")
	}
	// The encoder writes exceptions in ascending order. Consume them in
	// place instead of allocating a hash table and probing it at every sample.
	packed := payload[8 : 8+packedLen]
	exceptions := payload[8+packedLen:]
	nextException := count
	if len(exceptions) > 0 {
		nextException = int(binary.LittleEndian.Uint16(exceptions))
	}
	value := int64(int32(binary.LittleEndian.Uint32(payload)))
	hi := lo + len(out)
	for i := 0; i < count; i++ {
		if int64(T(value)) != value {
			return fmt.Errorf("patched bitpack: overflow")
		}
		if i >= lo && i < hi {
			out[i-lo] = T(value)
		}
		if i == count-1 {
			break
		}
		if i == nextException {
			value += int64(int32(binary.LittleEndian.Uint32(exceptions[2:])))
			exceptions = exceptions[6:]
			nextException = count
			if len(exceptions) > 0 {
				nextException = int(binary.LittleEndian.Uint16(exceptions))
			}
		} else {
			value += signExtend(readBits(packed, i*width, width), width)
		}
	}
	if len(exceptions) > 0 {
		return fmt.Errorf("patched bitpack: invalid exception")
	}
	return nil
}

func fitsSigned(value int64, width int) bool {
	if width == 0 {
		return value == 0
	}
	limit := int64(1) << (width - 1)
	return value >= -limit && value < limit
}

func writeBits(dst []byte, offset, width int, value uint64) {
	word := (value & ((uint64(1) << width) - 1)) << (offset & 7)
	for i := offset >> 3; word != 0; i++ {
		dst[i] |= byte(word)
		word >>= 8
	}
}

func readBits(src []byte, offset, width int) uint64 {
	if width == 0 {
		return 0
	}
	tail := src[offset>>3:]
	var word uint64
	if len(tail) >= 8 {
		word = binary.LittleEndian.Uint64(tail)
	} else {
		for i, b := range tail {
			word |= uint64(b) << (8 * i)
		}
	}
	return (word >> (offset & 7)) & ((uint64(1) << width) - 1)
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
