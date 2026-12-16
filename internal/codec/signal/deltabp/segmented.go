package deltabp

import (
	"encoding/binary"
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/segment"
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
		width := deltaWidth(samples)
		if maxBytes > 0 && deltaBlobSize(len(samples), headerSize, width) >= maxBytes {
			return nil, nil
		}
		if deltaBlobSize(len(samples), headerSize, width) > limit {
			return nil, fmt.Errorf("delta payload exceeds %d bytes", limit)
		}
		return appendDelta(nil, samples, headerSize, width), nil
	}

	segments := (len(samples)-1)/segmentSize + 1
	var localWidths [32]uint8
	widths := localWidths[:0]
	if segments > len(localWidths) {
		widths = make([]uint8, 0, segments)
	}
	size := 8
	for start := 0; start < len(samples); {
		end := min(start+segmentSize, len(samples))
		width := deltaWidth(samples[start:end])
		widths = append(widths, uint8(width))
		size += 4 + deltaBlobSize(end-start, headerSize, width)
		if size > limit {
			return nil, fmt.Errorf("segmented delta payload exceeds %d bytes", limit)
		}
		if maxBytes > 0 && size >= maxBytes {
			return nil, nil
		}
		start = end
	}

	out := make([]byte, 0, size)
	out = append(out, segment.Magic...)
	out = binary.LittleEndian.AppendUint32(out, uint32(segments))
	start := 0
	for _, width := range widths {
		end := min(start+segmentSize, len(samples))
		out = binary.LittleEndian.AppendUint32(out, uint32(end-start))
		out = appendDelta(out, samples[start:end], headerSize, uint(width))
		start = end
	}
	return out, nil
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
		if width > maxWidth || n == 1 && width != 0 {
			return nil, fmt.Errorf("invalid segment %d bit width %d", i, width)
		}
		size := uint64(header) + (uint64(n-1)*uint64(width)+7)/8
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
			unpackWindow(dst, data[header:size], seed, width, lo)
		}
		data = data[size:]
		pos += n
	}
	if pos != total || len(data) != 0 || len(out) != end-start {
		return nil, fmt.Errorf("delta framing mismatch: decoded %d of %d samples, %d trailing bytes", pos, total, len(data))
	}
	return out, nil
}

// SegmentedSize counts the unwrapped payload, including segment padding.
// The first sample occupies two bytes for INT16 and four for INT24.
func SegmentedSize[T int16 | int32](x []T, segmentSize int) int {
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
	if len(x) <= segmentSize {
		return deltaBlobSize(len(x), header, deltaWidth(x))
	}
	total := 8
	for len(x) > 0 {
		n := min(segmentSize, len(x))
		total += 4 + deltaBlobSize(n, header, deltaWidth(x[:n]))
		x = x[n:]
	}
	return total
}

// The caller validates the entire packed length. Reconstruct the prefix
// in a register, then stop as soon as the requested window is complete.
func unpackWindow[T int16 | int32](dst []T, packed []byte, value T, width byte, start int) {
	if width == 0 {
		for i := range dst {
			dst[i] = value
		}
		return
	}
	if start == 0 {
		dst[0] = value
	}
	var word uint64
	var available byte
	shift := 64 - width
	for i := 1; i < start+len(dst); i++ {
		for available < width {
			word |= uint64(packed[0]) << available
			packed = packed[1:]
			available += 8
		}
		value += T(int64(word<<shift) >> shift)
		word >>= width
		available -= width
		if i >= start {
			dst[i-start] = value
		}
	}
}
