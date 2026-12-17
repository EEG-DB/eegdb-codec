package deltabp

import (
	"encoding/binary"
	"fmt"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
)

// Segmented delta+bitpack 线格式（algo 0x01，采样数超过段长时）：
//
//	magic "EDBS" | u32 segment_count | 重复: u32 num_samples | deltabp_blob
//
// 短窗避免单个大跳变把整块的 bit-width 撑宽。
func EncodeSegmentedInt16(samples []int16, segmentSize int) ([]byte, error) {
	return encodeSegmented(samples, segmentSize, 3, 0)
}

func EncodeSegmentedInt16IfSmaller(samples []int16, segmentSize, maxBytes int) ([]byte, error) {
	return encodeSegmented(samples, segmentSize, 3, maxBytes)
}

func encodeSegmented[T ~int16 | ~int32](samples []T, segmentSize, headerSize, maxBytes int) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty samples")
	}
	if segmentSize <= 1 {
		segmentSize = segment.FallbackSamples
	}
	limit := block.DeltaLimit(len(samples), headerSize == 3)
	if len(samples) <= segmentSize {
		layout := segmentLayout(samples)
		if maxBytes > 0 && layout.size(len(samples), headerSize) >= maxBytes {
			return nil, nil
		}
		if layout.size(len(samples), headerSize) > limit {
			return nil, fmt.Errorf("delta payload exceeds %d bytes", limit)
		}
		return appendDeltaSegment(nil, samples, headerSize, layout), nil
	}

	segments := (len(samples)-1)/segmentSize + 1
	var localWidths [32]deltaLayout
	widths := localWidths[:0]
	if segments > len(localWidths) {
		widths = make([]deltaLayout, 0, segments)
	}
	size := 8
	for start := 0; start < len(samples); {
		end := min(start+segmentSize, len(samples))
		layout := segmentLayout(samples[start:end])
		widths = append(widths, layout)
		size += 4 + layout.size(end-start, headerSize)
		if size > limit {
			return nil, fmt.Errorf("segmented delta payload exceeds %d bytes", limit)
		}
		if maxBytes > 0 && size >= maxBytes {
			return nil, nil
		}
		start = end
	}

	return packSegments(samples, segmentSize, headerSize, size, widths), nil
}

func packSegments[T ~int16 | ~int32](samples []T, segmentSize, headerSize, size int, widths []deltaLayout) []byte {
	out := make([]byte, 0, size)
	out = append(out, segment.Magic...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(widths)))
	start := 0
	for _, width := range widths {
		end := min(start+segmentSize, len(samples))
		out = binary.LittleEndian.AppendUint32(out, uint32(end-start))
		out = appendDeltaSegment(out, samples[start:end], headerSize, width)
		start = end
	}
	return out
}

func DecodeSegmentedInt16(data []byte, numSamples int) ([]int16, error) {
	return DecodeSegmentedInt16Range(data, numSamples, 0, numSamples)
}

func DecodeSegmentedInt16Range(data []byte, numSamples, start, end int) ([]int16, error) {
	return decodeRange[int16](data, numSamples, start, end, 3, 17)
}

func EncodeSegmentedInt32(samples []int32, segmentSize int) ([]byte, error) {
	return encodeSegmented(samples, segmentSize, 5, 0)
}

func EncodeSegmentedInt32IfSmaller(samples []int32, segmentSize, maxBytes int) ([]byte, error) {
	return encodeSegmented(samples, segmentSize, 5, maxBytes)
}

func DecodeSegmentedInt32(data []byte, numSamples int) ([]int32, error) {
	return DecodeSegmentedInt32Range(data, numSamples, 0, numSamples)
}

func DecodeSegmentedInt32Range(data []byte, numSamples, start, end int) ([]int32, error) {
	return decodeRange[int32](data, numSamples, start, end, 5, 33)
}

// Validate the complete framing even on short reads. Only intersecting
// segments need delta reconstruction. Segment padding rounds up to bytes.
func decodeRange[T int16 | int32](data []byte, total, start, end, header int, maxWidth byte) ([]T, error) {
	if start < 0 || start > end || end > total {
		return nil, fmt.Errorf("invalid sample range [%d:%d) for %d samples", start, end, total)
	}
	if start == end && (total > 0 || len(data) == 0) {
		return nil, nil
	}
	segmented := segment.IsDeltaPayload(data)
	count := 1
	if segmented {
		count = int(binary.LittleEndian.Uint32(data[4:8]))
		data = data[8:]
		if count < 1 || count > total || count > len(data)/(header+4) {
			return nil, fmt.Errorf("invalid segment count %d", count)
		}
	}
	var out []T
	pos := 0
	for i := 0; i < count; i++ {
		n := total
		if segmented {
			if len(data) < 4 {
				return nil, fmt.Errorf("segment %d header truncated", i)
			}
			n = int(binary.LittleEndian.Uint32(data))
			data = data[4:]
		}
		if n <= 0 || n > total-pos || len(data) < header {
			return nil, fmt.Errorf("invalid segment %d length", i)
		}
		width := data[header-1]
		payloadStart := header
		var scale byte
		if width&shiftedDelta != 0 {
			width &^= shiftedDelta
			if len(data) <= header {
				return nil, fmt.Errorf("truncated delta shift")
			}
			scale = data[header]
			if width == 0 || scale == 0 || scale >= maxWidth-1 || int(width)+int(scale) > int(maxWidth) {
				return nil, fmt.Errorf("invalid delta shift %d for width %d", scale, width)
			}
			payloadStart++
		}
		if width > maxWidth || n == 1 && width != 0 {
			return nil, fmt.Errorf("invalid segment %d bit width %d", i, width)
		}
		size := uint64(payloadStart) + (uint64(n-1)*uint64(width)+7)/8
		if size > uint64(len(data)) {
			return nil, fmt.Errorf("segment %d blob truncated", i)
		}
		if pos < end && pos+n > start {
			if out == nil {
				out = make([]T, end-start)
			}
			lo, hi := max(start-pos, 0), min(end-pos, n)
			dst := out[pos+lo-start : pos+hi-start]
			seed := T(binary.LittleEndian.Uint16(data))
			if header == 5 {
				seed = T(binary.LittleEndian.Uint32(data))
			}
			unpackWindow(dst, data[payloadStart:size], seed, width, lo, scale)
		}
		data = data[size:]
		pos += n
	}
	if pos != total || len(data) != 0 || len(out) != end-start {
		return nil, fmt.Errorf("delta framing mismatch: decoded %d of %d samples, %d trailing bytes", pos, total, len(data))
	}
	return out, nil
}

// Plan retains exact segment widths for one candidate, never across chunks.
// Source samples must stay unchanged until Encode returns.
type Plan[T int16 | int32] struct {
	samples                   []T
	segmentSize, header, size int
	widths                    []deltaLayout
}

func (p Plan[T]) Size() int { return p.size }

func (p Plan[T]) Encode() ([]byte, error) {
	if p.size == 0 {
		return nil, fmt.Errorf("empty delta plan")
	}
	if limit := block.DeltaLimit(len(p.samples), p.header == 3); p.size > limit {
		return nil, fmt.Errorf("delta payload exceeds %d bytes", limit)
	}
	if len(p.widths) == 1 {
		return appendDeltaSegment(nil, p.samples, p.header, p.widths[0]), nil
	}
	return packSegments(p.samples, p.segmentSize, p.header, p.size, p.widths), nil
}

// SegmentedSize counts the unwrapped payload without retaining a plan.
func SegmentedSize[T int16 | int32](x []T, segmentSize int) int {
	return Analyze(x, segmentSize, nil)
}

// Analyze optionally retains the segment widths so the planner can encode
// its selected candidate without repeating the width scan.
func Analyze[T int16 | int32](x []T, segmentSize int, plan *Plan[T]) int {
	if plan != nil {
		*plan = Plan[T]{}
	}
	if len(x) == 0 {
		return 0
	}
	if segmentSize <= 1 {
		segmentSize = segment.FallbackSamples
	}
	header := 3
	if _, ok := any(x).([]int32); ok {
		header = 5
	}
	count := 1 + (len(x)-1)/segmentSize
	if plan != nil {
		*plan = Plan[T]{samples: x, segmentSize: segmentSize, header: header, widths: make([]deltaLayout, count)}
	}
	total := 0
	if count > 1 {
		total = 8 + 4*count
	}
	for i := 0; len(x) > 0; i++ {
		n := min(segmentSize, len(x))
		layout := segmentLayout(x[:n])
		total += layout.size(n, header)
		if plan != nil {
			plan.widths[i] = layout
		}
		x = x[n:]
	}
	if plan != nil {
		plan.size = total
	}
	return total
}

// DecodeFrameInto reconstructs a range from a single unsegmented AP frame.
func DecodeFrameInto[T int16 | int32](dst []T, data []byte, count, start int) error {
	header, maxWidth := 3, byte(17)
	if _, ok := any(dst).([]int32); ok {
		header, maxWidth = 5, 33
	}
	if len(data) < header || count <= 0 || start < 0 || start > count-len(dst) {
		return fmt.Errorf("invalid delta frame")
	}
	width := data[header-1]
	if width > maxWidth || count == 1 && width != 0 || len(data) != deltaBlobSize(count, header, uint(width)) {
		return fmt.Errorf("invalid delta frame width or size")
	}
	seed := T(binary.LittleEndian.Uint16(data))
	if header == 5 {
		seed = T(binary.LittleEndian.Uint32(data))
	}
	if len(dst) != 0 {
		unpackWindow(dst, data[header:], seed, width, start, 0)
	}
	return nil
}

// The caller validates the entire packed length. Reconstruct the prefix
// in a register, then stop as soon as the requested window is complete.
func unpackWindow[T int16 | int32](dst []T, packed []byte, value T, width byte, start int, scale byte) {
	if width == 0 {
		for i := range dst {
			dst[i] = value
		}
		return
	}
	if start == 0 {
		dst[0] = value
	}
	// Load an unaligned word for each delta. Even 33-bit
	// deltas also fit a 64-bit word with any initial bit offset.
	pos := uint64(0)
	shift := uint(64 - width)
	// Sign-extend and restore shared low bits in the same arithmetic shift.
	right := shift - uint(scale)
	i := 1
	stop := start + len(dst)
	for i < stop && pos/8+8 <= uint64(len(packed)) {
		word := binary.LittleEndian.Uint64(packed[pos/8:]) >> (pos & 7)
		value += T(int64(word<<shift) >> right)
		if i >= start {
			dst[i-start] = value
		}
		i++
		pos += uint64(width)
	}
	if i == stop {
		return
	}
	// At most seven bytes remain. Pad locally and never read past a frame.
	var tail [8]byte
	copy(tail[:], packed[pos/8:])
	word := binary.LittleEndian.Uint64(tail[:]) >> (pos & 7)
	for ; i < stop; i++ {
		value += T(int64(word<<shift) >> right)
		word >>= width
		if i >= start {
			dst[i-start] = value
		}
	}
}
