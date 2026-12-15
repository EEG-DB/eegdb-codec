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
	if start < 0 || end > numSamples || start > end {
		return nil, fmt.Errorf("invalid sample range [%d:%d) for %d samples", start, end, numSamples)
	}
	if start == end {
		return nil, nil
	}
	if !segment.IsDeltaPayload(data) {
		full, err := DeltaBitPackDecompress(data, numSamples)
		if err != nil {
			return nil, err
		}
		return full[start:end], nil
	}
	segCount := int(binary.LittleEndian.Uint32(data[4:8]))
	off := 8
	pos := 0
	out := make([]int16, 0, end-start)
	for i := 0; i < segCount; i++ {
		if off+4 > len(data) {
			return nil, fmt.Errorf("segment %d header truncated", i)
		}
		n := int(binary.LittleEndian.Uint32(data[off : off+4]))
		off += 4
		blen, err := segment.Int16DeltaBlobLen(data[off:], n)
		if err != nil {
			return nil, fmt.Errorf("segment %d: %w", i, err)
		}
		if off+blen > len(data) {
			return nil, fmt.Errorf("segment %d blob truncated", i)
		}
		segStart := pos
		segEnd := pos + n
		if segEnd <= start {
			off += blen
			pos = segEnd
			continue
		}
		if segStart >= end {
			break
		}
		seg, err := DeltaBitPackDecompress(data[off:off+blen], n)
		if err != nil {
			return nil, fmt.Errorf("segment %d decompress: %w", i, err)
		}
		localStart := 0
		if start > segStart {
			localStart = start - segStart
		}
		localEnd := n
		if end < segEnd {
			localEnd = end - segStart
		}
		out = append(out, seg[localStart:localEnd]...)
		off += blen
		pos = segEnd
	}
	if len(out) != end-start {
		return nil, fmt.Errorf("segmented range decode length mismatch: got %d want %d", len(out), end-start)
	}
	return out, nil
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
	if start < 0 || end > numSamples || start > end {
		return nil, fmt.Errorf("invalid sample range [%d:%d) for %d samples", start, end, numSamples)
	}
	if start == end {
		return nil, nil
	}
	if !segment.IsDeltaPayload(data) {
		full, err := DeltaBitPackDecompressInt32(data, numSamples)
		if err != nil {
			return nil, err
		}
		return full[start:end], nil
	}
	segCount := int(binary.LittleEndian.Uint32(data[4:8]))
	off := 8
	pos := 0
	out := make([]int32, 0, end-start)
	for i := 0; i < segCount; i++ {
		if off+4 > len(data) {
			return nil, fmt.Errorf("segment %d header truncated", i)
		}
		n := int(binary.LittleEndian.Uint32(data[off : off+4]))
		off += 4
		blen, err := segment.Int32DeltaBlobLen(data[off:], n)
		if err != nil {
			return nil, fmt.Errorf("segment %d: %w", i, err)
		}
		if off+blen > len(data) {
			return nil, fmt.Errorf("segment %d blob truncated", i)
		}
		segStart := pos
		segEnd := pos + n
		if segEnd <= start {
			off += blen
			pos = segEnd
			continue
		}
		if segStart >= end {
			break
		}
		seg, err := DeltaBitPackDecompressInt32(data[off:off+blen], n)
		if err != nil {
			return nil, fmt.Errorf("segment %d decompress: %w", i, err)
		}
		localStart := 0
		if start > segStart {
			localStart = start - segStart
		}
		localEnd := n
		if end < segEnd {
			localEnd = end - segStart
		}
		out = append(out, seg[localStart:localEnd]...)
		off += blen
		pos = segEnd
	}
	if len(out) != end-start {
		return nil, fmt.Errorf("segmented range decode length mismatch: got %d want %d", len(out), end-start)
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
