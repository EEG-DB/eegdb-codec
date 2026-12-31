// Package columnar implements lossless low-cardinality and shuffled PCM coding.
// Payload v1 has a version and mode byte. Modes 0/1 are runs/dictionary;
// modes 2/3 are independently decodable byte/bit-shuffled Zstd frames.
// Mode 4 stores an ordered alphabet with predictive Rice-coded ranks.
package columnar

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"unsafe"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

const MaxSamples = 1 << 20
const maxFrameSamples = 2048

func mapped(v int32) uint64   { return uint64(uint32(v<<1) ^ uint32(v>>31)) }
func unmapped(v uint64) int32 { return int32(uint32(v>>1) ^ uint32(-int32(v&1))) }

// Discrete compares run and dictionary sizes before either is emitted.
func Discrete[T ~int16 | ~int32](samples []T) ([]byte, bool) {
	return DiscreteIfSmaller(samples, len(samples)*3)
}

// DiscreteIfSmaller requires a strict improvement over both raw and limit.
// A dictionary has 16 entries, but a run stream can hold many distinct values.
func DiscreteIfSmaller[T ~int16 | ~int32](samples []T, limit int) ([]byte, bool) {
	if len(samples) < 1 || len(samples) > MaxSamples {
		return nil, false
	}
	limit = min(limit, len(samples)*min(3, int(unsafe.Sizeof(samples[0]))))
	if limit <= 4 {
		return nil, false
	}
	var dictionary [16]int32
	cardinality, runBytes := 0, 2
	previous := int32(samples[0])
	length := 0
	for i, v := range samples {
		value := int32(v)
		if length > 0 && value == previous {
			length++
			continue
		}
		if value < -(1<<23) || value >= 1<<23 {
			return nil, false
		}
		if length > 0 {
			runBytes += uvarintSize(mapped(previous)) + uvarintSize(uint64(length))
		}
		previous, length = value, 1
		if cardinality <= len(dictionary) {
			slot := 0
			for slot < cardinality && dictionary[slot] != value {
				slot++
			}
			if slot == cardinality {
				if cardinality < len(dictionary) {
					dictionary[cardinality] = value
				} else if i < 32 && !likelyRuns(samples[i:]) {
					// Dense waveforms should pay only a short probe.
					return nil, false
				}
				cardinality++
			}
		}
		if cardinality > len(dictionary) && runBytes+2 >= limit {
			return nil, false
		}
	}
	runBytes += uvarintSize(mapped(previous)) + uvarintSize(uint64(length))
	width := bits.Len(uint(cardinality - 1))
	dictionaryBytes := limit
	if cardinality <= len(dictionary) {
		dictionaryBytes = 3 + (len(samples)*width+7)/8
		for _, v := range dictionary[:cardinality] {
			dictionaryBytes += uvarintSize(mapped(v))
		}
	}
	if min(runBytes, dictionaryBytes) >= limit {
		return nil, false
	}
	if runBytes <= dictionaryBytes {
		out := make([]byte, 2, runBytes)
		out[0] = 1
		previous, length = int32(samples[0]), 0
		appendRun := func() {
			out = binary.AppendUvarint(out, mapped(previous))
			out = binary.AppendUvarint(out, uint64(length))
		}
		for _, v := range samples {
			if int32(v) != previous {
				appendRun()
				previous = int32(v)
				length = 0
			}
			length++
		}
		appendRun()
		return out, true
	}
	out := make([]byte, 3, dictionaryBytes)
	out[0], out[1], out[2] = 1, 1, byte(cardinality)
	for _, v := range dictionary[:cardinality] {
		out = binary.AppendUvarint(out, mapped(v))
	}
	offset := len(out)
	out = append(out, make([]byte, (len(samples)*width+7)/8)...)
	for i, v := range samples {
		index := 0
		for dictionary[index] != int32(v) {
			index++
		}
		if width > 0 {
			position := i * width
			out[offset+position/8] |= byte(index << (position % 8))
			if position%8+width > 8 {
				out[offset+position/8+1] |= byte(index >> (8 - position%8))
			}
		}
	}
	return out, true
}

func likelyRuns[T ~int16 | ~int32](x []T) bool {
	n := min(16, len(x)-1)
	equal := 0
	for i := 0; i < n; i++ {
		j := i * (len(x) - 2) / max(1, n-1)
		if x[j] == x[j+1] {
			equal++
		}
	}
	return equal > 0 && equal*2 >= n
}

func uvarintSize(v uint64) int { return max(1, (bits.Len64(v)+6)/7) }

// BestDiscrete compares runs, the direct dictionary and ordered levels.
// A nil result means none of them beat the raw PCM size.
func BestDiscrete[T ~int16 | ~int32](samples []T, sampleBits int) []byte {
	budget := len(samples) * (sampleBits / 8)
	best, _ := DiscreteIfSmaller(samples, budget)
	if best != nil {
		budget = len(best)
	}
	if candidate := RankedIfSmaller(samples, budget); candidate != nil {
		best = candidate
	}
	return best
}

// Encode compares discrete coding and independent shuffled frames. Plane coding
// is optional because its scalar bit transpose costs more CPU than byte shuffle.
func Encode[T ~int16 | ~int32](samples []T, sampleBits, frameSamples int, planes bool) ([]byte, error) {
	if len(samples) < 1 || len(samples) > MaxSamples || (sampleBits != 16 && sampleBits != 24) || frameSamples < 1 || frameSamples > maxFrameSamples {
		return nil, fmt.Errorf("invalid columnar shape")
	}
	for _, v := range samples {
		if int64(v) < -(int64(1)<<(sampleBits-1)) || int64(v) >= int64(1)<<(sampleBits-1) {
			return nil, fmt.Errorf("columnar sample out of range")
		}
	}
	best := BestDiscrete(samples, sampleBits)
	if best != nil && len(best) <= 8 {
		return best, nil
	}
	for mode := byte(2); mode <= 3; mode++ {
		if mode == 3 && !planes {
			break
		}
		out := []byte{1, mode, byte(frameSamples), byte(frameSamples >> 8)}
		for start := 0; start < len(samples); start += frameSamples {
			values := samples[start:min(start+frameSamples, len(samples))]
			shuffled := shuffle(values, sampleBits, mode == 3)
			compressed, algo, err := block.Wrap(shuffled, wire.AlgoColumnar, block.BlockCodecZstd)
			if err != nil {
				return nil, err
			}
			if algo == wire.AlgoZstd && len(compressed) < len(values)*(sampleBits/8) {
				out = binary.AppendUvarint(out, uint64(len(compressed))<<1)
				out = append(out, compressed...)
			} else {
				size := len(values) * (sampleBits / 8)
				out = binary.AppendUvarint(out, uint64(size)<<1|1)
				for _, v := range values {
					for b := 0; b < sampleBits/8; b++ {
						out = append(out, byte(int32(v)>>uint(8*b)))
					}
				}
			}
		}
		if best == nil || len(out) < len(best) {
			best = out
		}
	}
	return best, nil
}
func shuffle[T ~int16 | ~int32](samples []T, sampleBits int, planes bool) []byte {
	if !planes {
		out := make([]byte, len(samples)*(sampleBits/8))
		for i, v := range samples {
			for b := 0; b < sampleBits/8; b++ {
				out[b*len(samples)+i] = byte(int32(v) >> uint(8*b))
			}
		}
		return out
	}
	stride := (len(samples) + 7) / 8
	out := make([]byte, stride*sampleBits)
	for i, v := range samples {
		for b := 0; b < sampleBits; b++ {
			out[b*stride+i/8] |= byte((uint32(v)>>uint(b))&1) << uint(i%8)
		}
	}
	return out
}

func Decode16(data []byte, n, start, end int) ([]int16, error) {
	if IsRanked(data) {
		return decodeRanked[int16](data, n, start, end, 16)
	}
	values, err := Decode(data, n, start, end, 16)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(values))
	for i, v := range values {
		out[i] = int16(v)
	}
	return out, nil
}
func Decode24(data []byte, n, start, end int) ([]int32, error) {
	return Decode(data, n, start, end, 24)
}
func Decode(data []byte, n, start, end, sampleBits int) ([]int32, error) {
	if (sampleBits != 16 && sampleBits != 24) || n < 1 || n > MaxSamples || start < 0 || end < start || end > n || len(data) < 2 || data[0] != 1 || data[1] > rankedMode {
		return nil, fmt.Errorf("invalid columnar payload")
	}
	mode := data[1]
	if mode == rankedMode {
		return decodeRanked[int32](data, n, start, end, sampleBits)
	}
	offset := 2
	out := make([]int32, end-start)
	readVar := func() (uint64, error) {
		v, used := binary.Uvarint(data[offset:])
		if used <= 0 {
			return 0, fmt.Errorf("invalid columnar varint")
		}
		offset += used
		return v, nil
	}
	readValue := func() (int32, error) {
		v, e := readVar()
		if e != nil || v > uint64(^uint32(0)) {
			return 0, fmt.Errorf("invalid columnar value")
		}
		x := unmapped(v)
		if int64(x) < -(int64(1)<<(sampleBits-1)) || int64(x) >= int64(1)<<(sampleBits-1) {
			return 0, fmt.Errorf("columnar value out of range")
		}
		return x, nil
	}
	switch mode {
	case 0:
		count := 0
		for offset < len(data) {
			value, e := readValue()
			if e != nil {
				return nil, e
			}
			run, e := readVar()
			if e != nil || run == 0 || run > uint64(n-count) {
				return nil, fmt.Errorf("invalid columnar run")
			}
			next := count + int(run)
			for i := max(start, count); i < min(end, next); i++ {
				out[i-start] = value
			}
			count = next
		}
		if count != n {
			return nil, fmt.Errorf("columnar sample count mismatch")
		}
	case 1:
		if offset == len(data) {
			return nil, fmt.Errorf("missing columnar dictionary")
		}
		size := int(data[offset])
		offset++
		if size < 1 || size > 16 {
			return nil, fmt.Errorf("invalid columnar dictionary")
		}
		var dict [16]int32
		for i := 0; i < size; i++ {
			v, e := readValue()
			if e != nil {
				return nil, e
			}
			dict[i] = v
		}
		width := bits.Len(uint(size - 1))
		if len(data)-offset != (n*width+7)/8 {
			return nil, fmt.Errorf("columnar dictionary length mismatch")
		}
		// When every code is valid, the length and dictionary checks prove
		// that skipped indices are valid too. Keep strict validation for
		// dictionaries with unused codes, including outside the requested span.
		if size == 1 {
			for i := range out {
				out[i] = dict[0]
			}
		} else {
			lo, hi := start, end
			if size != 1<<width {
				lo, hi = 0, n
			}
			mask := byte((1 << width) - 1)
			for i := lo; i < hi; i++ {
				pos := i * width
				shift := pos % 8
				index := data[offset+pos/8] >> shift
				if shift+width > 8 {
					index |= data[offset+pos/8+1] << (8 - shift)
				}
				index &= mask
				if int(index) >= size {
					return nil, fmt.Errorf("invalid columnar dictionary index")
				}
				if i >= start && i < end {
					out[i-start] = dict[index]
				}
			}
		}
		offset = len(data)
	case 2, 3:
		if len(data) < 4 {
			return nil, fmt.Errorf("missing columnar frame header")
		}
		frame := int(binary.LittleEndian.Uint16(data[2:4]))
		offset = 4
		if frame < 1 || frame > maxFrameSamples {
			return nil, fmt.Errorf("invalid columnar frame size")
		}
		for lo := 0; lo < n; lo += frame {
			hi := min(lo+frame, n)
			tag, e := readVar()
			if e != nil {
				return nil, e
			}
			size := tag >> 1
			if size > uint64(len(data)-offset) {
				return nil, fmt.Errorf("truncated columnar frame")
			}
			body := data[offset : offset+int(size)]
			offset += int(size)
			expected := (hi - lo) * (sampleBits / 8)
			if tag&1 != 0 {
				if len(body) != expected {
					return nil, fmt.Errorf("invalid raw columnar frame")
				}
			} else {
				if mode == 3 {
					expected = ((hi - lo + 7) / 8) * sampleBits
				}
				// The wrapper's declared size is checked before the bounded decompression.
				if len(body) < block.HeaderSize || body[0] != byte(wire.AlgoColumnar) || int(binary.LittleEndian.Uint32(body[1:5])) != expected {
					return nil, fmt.Errorf("invalid columnar decoded length")
				}
			}
			if hi <= start || lo >= end {
				continue
			}
			raw := tag&1 != 0
			if !raw {
				body, e = block.DecompressZstdRawBounded(body[block.HeaderSize:], expected)
				if e != nil {
					return nil, e
				}
				if len(body) != expected {
					return nil, fmt.Errorf("invalid columnar frame")
				}
			}
			for i := max(lo, start); i < min(hi, end); i++ {
				j := i - lo
				var value uint32
				switch {
				case raw:
					for b := 0; b < sampleBits/8; b++ {
						value |= uint32(body[j*(sampleBits/8)+b]) << uint(b*8)
					}
				case mode == 2:
					for b := 0; b < sampleBits/8; b++ {
						value |= uint32(body[b*(hi-lo)+j]) << uint(b*8)
					}
				default:
					stride := (hi - lo + 7) / 8
					for b := 0; b < sampleBits; b++ {
						value |= uint32((body[b*stride+j/8]>>uint(j%8))&1) << uint(b)
					}
				}
				out[i-start] = int32(value<<uint(32-sampleBits)) >> uint(32-sampleBits)
			}
		}
	}
	if offset != len(data) {
		return nil, fmt.Errorf("trailing columnar data")
	}
	return out, nil
}
