package deltabp

import (
	"encoding/binary"
	"fmt"
	"math/bits"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
)

// Segmented delta+bitpack 线格式（algo 0x01，选择多段时）：
//
//	magic "EDBS" | u32 segment_count | 重复: u32 num_samples | deltabp_blob
//
// 短窗避免单个大跳变把整块的 bit-width 撑宽。
func Encode[T int16 | int32](samples []T) ([]byte, error) {
	return EncodeIfSmaller(samples, 0)
}

// EncodeIfSmaller skips packing if the plan cannot beat a positive budget.
func EncodeIfSmaller[T int16 | int32](samples []T, maxBytes int) ([]byte, error) {
	// All candidate cuts lie on tile boundaries. Within each tile the
	// deltas must be stored even if we drop every bridge, header and pad bit.
	// This conservative lower bound rejects losing cache-hit challengers
	// before allocating a path or running dynamic programming.
	if maxBytes > 0 && maxBytes <= len(samples)*5 && len(samples) >= 256 {
		budget := uint64(maxBytes) * 8
		var lower uint64
		for i := 0; i < len(samples); i += planningStride {
			tile := samples[i:min(i+planningStride, len(samples))]
			z, r := deltaStats(tile)
			if r != 0 {
				lower += uint64(len(tile)-1) * uint64(bits.Len64(z)-bits.TrailingZeros64(r))
				if lower >= budget {
					return nil, nil
				}
			}
		}
	}
	var p Plan[T]
	if size := Analyze(samples, &p); maxBytes > 0 && size >= maxBytes {
		return nil, nil
	}
	return p.Encode()
}

func DecodeSegmentedInt16(data []byte, numSamples int) ([]int16, error) {
	return DecodeSegmentedInt16Range(data, numSamples, 0, numSamples)
}

func DecodeSegmentedInt16Range(data []byte, numSamples, start, end int) ([]int16, error) {
	return decodeRange[int16](data, numSamples, start, end, 3, 17)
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
	return scan[T](data, total, start, end, header, maxWidth, nil, nil)
}

func NewDirectory(data []byte, n int, is24 bool) (segment.Directory, error) {
	var d segment.Directory
	header, width := 3, byte(17)
	if is24 {
		header, width = 5, 33
	}
	_, err := scan[int32](data, n, 0, 0, header, width, nil, &d)
	return d, err
}

func ReadIndexed[T int16 | int32](data []byte, n, start, end int, d segment.Directory) ([]T, error) {
	header, width := 3, byte(17)
	if _, ok := any(T(0)).(int32); ok {
		header, width = 5, 33
	}
	return scan[T](data, n, start, end, header, width, d, nil)
}

func scan[T int16 | int32](data []byte, total, start, end, header int, maxWidth byte, dir segment.Directory, build *segment.Directory) ([]T, error) {
	original := data
	if start < 0 || start > end || end > total {
		return nil, fmt.Errorf("invalid sample range [%d:%d) for %d samples", start, end, total)
	}
	if build == nil && start == end && (total > 0 || len(data) == 0) {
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
	stride := segment.DirectoryStride(count)
	first := 0
	if len(dir) > 0 {
		first = dir.Find(start)
		pos = dir[first].Sample
		data = original[dir[first].Offset:]
	}
	for i := first * stride; i < count; i++ {
		if build != nil && i%stride == 0 {
			*build = append(*build, segment.Boundary{Sample: pos, Offset: len(original) - len(data)})
		}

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
		if len(dir) > 0 && pos >= end {
			return out, nil
		}
	}
	if pos != total || len(data) != 0 || len(out) != end-start {
		return nil, fmt.Errorf("delta framing mismatch: decoded %d of %d samples, %d trailing bytes", pos, total, len(data))
	}
	return out, nil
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
