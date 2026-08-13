package deltabp

import (
	"encoding/binary"
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/segment"
)

// Segmented delta+bitpack 线格式（algo 0x01，采样数超过段长时）：
//
//	magic "EDBS" | u32 segment_count | 重复: u32 num_samples | deltabp_blob
//
// 短窗避免单个大跳变把整块的 bit-width 撑宽。
func EncodeSegmentedInt16(samples []int16, segmentSize int) ([]byte, error) {
	if segmentSize <= 1 {
		segmentSize = segment.FallbackSamples
	}
	if len(samples) <= segmentSize {
		return DeltaBitPackCompress(samples)
	}

	type piece struct {
		n    uint32
		blob []byte
	}
	var parts []piece
	for off := 0; off < len(samples); {
		end := off + segmentSize
		if end > len(samples) {
			end = len(samples)
		}
		blob, err := DeltaBitPackCompress(samples[off:end])
		if err != nil {
			return nil, err
		}
		parts = append(parts, piece{n: uint32(end - off), blob: blob})
		off = end
	}

	size := 8
	for _, p := range parts {
		size += 4 + len(p.blob)
	}
	out := make([]byte, 0, size)
	out = append(out, segment.Magic...)
	var cnt [4]byte
	binary.LittleEndian.PutUint32(cnt[:], uint32(len(parts)))
	out = append(out, cnt[:]...)
	for _, p := range parts {
		var n [4]byte
		binary.LittleEndian.PutUint32(n[:], p.n)
		out = append(out, n[:]...)
		out = append(out, p.blob...)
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
	if isResidualPayload(data) {
		return decodeResidualInt16Range(data, numSamples, start, end)
	}
	if isPredictivePayload(data) {
		return decodePredictiveInt16Range(data, numSamples, start, end)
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
	if segmentSize <= 1 {
		segmentSize = segment.FallbackSamples
	}
	if len(samples) <= segmentSize {
		return DeltaBitPackCompressInt32(samples)
	}

	type piece struct {
		n    uint32
		blob []byte
	}
	var parts []piece
	for off := 0; off < len(samples); {
		end := off + segmentSize
		if end > len(samples) {
			end = len(samples)
		}
		blob, err := DeltaBitPackCompressInt32(samples[off:end])
		if err != nil {
			return nil, err
		}
		parts = append(parts, piece{n: uint32(end - off), blob: blob})
		off = end
	}

	size := 8
	for _, p := range parts {
		size += 4 + len(p.blob)
	}
	out := make([]byte, 0, size)
	out = append(out, segment.Magic...)
	var cnt [4]byte
	binary.LittleEndian.PutUint32(cnt[:], uint32(len(parts)))
	out = append(out, cnt[:]...)
	for _, p := range parts {
		var n [4]byte
		binary.LittleEndian.PutUint32(n[:], p.n)
		out = append(out, n[:]...)
		out = append(out, p.blob...)
	}
	return out, nil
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
	if isResidualPayload(data) {
		return decodeResidualInt32Range(data, numSamples, start, end)
	}
	if isPredictivePayload(data) {
		return decodePredictiveInt32Range(data, numSamples, start, end)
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
