package simple8b

import (
	"encoding/binary"
	"fmt"
)

const maxSimple8bValue = uint64(1<<60 - 1)

// Compress applies delta-of-delta + Simple8b encoding for int64 samples.
func Compress(samples []int64) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty int64 samples")
	}
	if len(samples) == 1 {
		out := make([]byte, 8)
		binary.LittleEndian.PutUint64(out, uint64(samples[0]))
		return out, nil
	}

	dod := make([]uint64, len(samples)-1)
	dod[0] = zigzagEncode64(samples[1] - samples[0])
	prevDelta := samples[1] - samples[0]
	for i := 2; i < len(samples); i++ {
		delta := samples[i] - samples[i-1]
		dod[i-1] = zigzagEncode64(delta - prevDelta)
		prevDelta = delta
	}

	encoded, err := simple8bEncode(dod)
	if err != nil {
		return nil, err
	}

	out := make([]byte, 8+4+len(encoded)*8)
	binary.LittleEndian.PutUint64(out[0:8], uint64(samples[0]))
	binary.LittleEndian.PutUint32(out[8:12], uint32(len(encoded)))
	for i, w := range encoded {
		binary.LittleEndian.PutUint64(out[12+i*8:], w)
	}
	return out, nil
}

// Decompress reverses Compress for numSamples int64 values.
func Decompress(data []byte, numSamples int) ([]int64, error) {
	return DecompressRange(data, numSamples, 0, numSamples)
}

// DecompressRange accumulates deltas through end and checks the remaining
// selector counts without materializing intermediate words or samples.
func DecompressRange(data []byte, numSamples, start, end int) ([]int64, error) {
	if numSamples <= 0 || start < 0 || end < start || end > numSamples || len(data) < 8 {
		return nil, fmt.Errorf("invalid int64 payload or range")
	}
	value := int64(binary.LittleEndian.Uint64(data))
	if numSamples == 1 {
		if len(data) != 8 {
			return nil, fmt.Errorf("invalid int64 seed length")
		}
		if start == end {
			return nil, nil
		}
		return []int64{value}, nil
	}
	if len(data) < 12 || uint64(binary.LittleEndian.Uint32(data[8:]))*8 != uint64(len(data)-12) {
		return nil, fmt.Errorf("int64 dod payload size mismatch")
	}
	data = data[12:]
	if (numSamples-2)/240 >= len(data)/8 {
		return nil, fmt.Errorf("simple8b decode short")
	}
	out := make([]int64, end-start)
	if start == 0 && end > 0 {
		out[0] = value
	}
	var delta int64
	pos := 1
	for len(data) > 0 {
		word := binary.LittleEndian.Uint64(data)
		data = data[8:]
		selector := word >> 60
		width, count := selectorBitsCount(selector)
		if selector < 2 {
			count = 240 >> selector
			// Run selectors encode a constant zigzag value of zero or one.
			word = selector
		}
		mask := uint64(1)<<width - 1
		if selector < 2 {
			mask = 1
		}
		for i := pos; i < min(end, pos+count); i++ {
			delta += zigzagDecode64(word & mask)
			value += delta
			if i >= start {
				out[i-start] = value
			}
			word >>= width
		}
		pos += count
		if pos >= numSamples {
			if len(data) != 0 {
				return nil, fmt.Errorf("simple8b trailing words")
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("simple8b decode short: got %d want %d", pos, numSamples)
}

func DecodeRaw(data []byte, numSamples int) ([]int64, error) {
	return DecodeRawRange(data, numSamples, 0, numSamples)
}

func DecodeRawRange(data []byte, numSamples, start, end int) ([]int64, error) {
	if numSamples <= 0 || len(data)%8 != 0 || len(data)/8 != numSamples || start < 0 || end < start || end > numSamples {
		return nil, fmt.Errorf("invalid int64 raw size or range")
	}
	out := make([]int64, end-start)
	for i := range out {
		out[i] = int64(binary.LittleEndian.Uint64(data[(start+i)*8:]))
	}
	return out, nil
}

func zigzagEncode64(v int64) uint64 {
	return uint64((v << 1) ^ (v >> 63))
}

func zigzagDecode64(v uint64) int64 {
	return int64((v >> 1) ^ uint64(-(int64(v & 1))))
}

func simple8bEncode(values []uint64) ([]uint64, error) {
	if len(values) == 0 {
		return nil, nil
	}
	for i, value := range values {
		if value > maxSimple8bValue {
			return nil, fmt.Errorf("simple8b value at %d requires more than 60 bits", i)
		}
	}
	out := make([]uint64, 0, (len(values)+59)/60)
	i := 0
	for i < len(values) {
		rest := values[i:]
		if rest[0] == 0 {
			n := countRun(rest[:min(240, len(rest))], 0, 0)
			if n == 240 || n == len(rest) {
				out = append(out, 0)
				i += n
				continue
			}
		}
		if rest[0] == 1 && len(rest) >= 120 && countRun(rest[:120], 0, 1) == 120 {
			out = append(out, (1<<60)|1)
			i += 120
			continue
		}
		// A normal word holds at most sixty values. A short zero run
		// before a nonzero must use a real word, never the 240-zero tag.
		width := max(uint8(1), maxBitsForRest(rest[:min(len(rest), 60)]))
		word, consumed, err := packWord(rest, width)
		if err != nil {
			return nil, err
		}
		out = append(out, word)
		i += consumed
	}
	return out, nil
}

func countRun(values []uint64, start int, v uint64) int {
	n := 0
	for i := start; i < len(values) && values[i] == v; i++ {
		n++
	}
	return n
}

func maxBitsForRest(values []uint64) uint8 {
	max := uint64(0)
	for _, v := range values {
		if v > max {
			max = v
		}
	}
	if max == 0 {
		return 0
	}
	bits := uint8(0)
	for max > 0 {
		max >>= 1
		bits++
	}
	return bits
}

func selectorBitsCount(selector uint64) (bits int, count int) {
	switch selector {
	case 2:
		return 1, 60
	case 3:
		return 2, 30
	case 4:
		return 3, 20
	case 5:
		return 4, 15
	case 6:
		return 5, 12
	case 7:
		return 6, 10
	case 8:
		return 7, 8
	case 9:
		return 8, 7
	case 10:
		return 10, 6
	case 11:
		return 12, 5
	case 12:
		return 15, 4
	case 13:
		return 20, 3
	case 14:
		return 30, 2
	case 15:
		return 60, 1
	default:
		return 0, 0
	}
}

func packWord(values []uint64, maxBits uint8) (word uint64, consumed int, err error) {
	if len(values) == 0 {
		return 0, 0, fmt.Errorf("packWord on empty slice")
	}
	if maxBits == 0 {
		return 0, 240, nil
	}
	selector := bitsToSelector(maxBits)
	bits, count := selectorBitsCount(selector)
	if bits == 0 || count == 0 {
		return 0, 0, fmt.Errorf("no selector for %d bits", maxBits)
	}
	if count > len(values) {
		count = len(values)
	}
	mask := uint64((1 << bits) - 1)
	payload := uint64(0)
	for i := 0; i < count; i++ {
		if values[i] > mask {
			count = i
			break
		}
		payload |= (values[i] & mask) << uint(bits*i)
	}
	if count == 0 {
		selector = 15
		bits, count = 60, 1
		payload = values[0]
	}
	return (selector << 60) | (payload & ((1 << 60) - 1)), count, nil
}

func bitsToSelector(bits uint8) uint64 {
	switch {
	case bits <= 1:
		return 2
	case bits <= 2:
		return 3
	case bits <= 3:
		return 4
	case bits <= 4:
		return 5
	case bits <= 5:
		return 6
	case bits <= 6:
		return 7
	case bits <= 7:
		return 8
	case bits <= 8:
		return 9
	case bits <= 10:
		return 10
	case bits <= 12:
		return 11
	case bits <= 15:
		return 12
	case bits <= 20:
		return 13
	case bits <= 30:
		return 14
	default:
		return 15
	}
}
