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
	if numSamples <= 0 {
		return nil, fmt.Errorf("invalid numSamples: %d", numSamples)
	}
	if len(data) < 8 {
		return nil, fmt.Errorf("int64 dod payload too short")
	}
	if numSamples == 1 {
		return []int64{int64(binary.LittleEndian.Uint64(data[0:8]))}, nil
	}
	if len(data) < 12 {
		return nil, fmt.Errorf("int64 dod payload missing simple8b length")
	}
	first := int64(binary.LittleEndian.Uint64(data[0:8]))
	wordCount := int(binary.LittleEndian.Uint32(data[8:12]))
	want := 12 + wordCount*8
	if len(data) != want {
		return nil, fmt.Errorf("int64 dod payload size mismatch: got %d want %d", len(data), want)
	}

	words := make([]uint64, wordCount)
	for i := 0; i < wordCount; i++ {
		words[i] = binary.LittleEndian.Uint64(data[12+i*8:])
	}

	dod, err := simple8bDecode(words, numSamples-1)
	if err != nil {
		return nil, err
	}

	out := make([]int64, numSamples)
	out[0] = first
	if numSamples == 1 {
		return out, nil
	}
	delta := zigzagDecode64(dod[0])
	out[1] = first + delta
	for i := 2; i < numSamples; i++ {
		delta += zigzagDecode64(dod[i-1])
		out[i] = out[i-1] + delta
	}
	return out, nil
}

// DecodeRaw decodes the little-endian fallback used when a delta cannot be
// represented by Simple8b without losing bits.
func DecodeRaw(data []byte, numSamples int) ([]int64, error) {
	if numSamples <= 0 {
		return nil, fmt.Errorf("invalid numSamples: %d", numSamples)
	}
	if len(data) != numSamples*8 {
		return nil, fmt.Errorf("int64 raw size mismatch: got %d want %d", len(data), numSamples*8)
	}
	out := make([]int64, numSamples)
	for index := range out {
		out[index] = int64(binary.LittleEndian.Uint64(data[index*8:]))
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
		if values[i] == 0 {
			n := countRun(values, i, 0)
			for n >= 240 {
				out = append(out, 0)
				n -= 240
				i += 240
			}
			if n > 0 {
				// Selector 0 represents 240 zeroes, while selector 1 represents
				// 120 ones. A short zero run followed by non-zero values must be
				// packed with those following values instead of pretending that
				// the rest of the input is zero.
				word, consumed, err := packWord(values[i:], maxBitsForRest(values[i:]))
				if err != nil {
					return nil, err
				}
				out = append(out, word)
				i += consumed
			}
			continue
		}
		if values[i] == 1 {
			n := countRun(values, i, 1)
			if n >= 120 {
				out = append(out, (1<<60)|1)
				i += 120
				continue
			}
		}
		word, consumed, err := packWord(values[i:], maxBitsForRest(values[i:]))
		if err != nil {
			return nil, err
		}
		out = append(out, word)
		i += consumed
	}
	return out, nil
}

func simple8bDecode(words []uint64, want int) ([]uint64, error) {
	out := make([]uint64, 0, want)
	for _, word := range words {
		selector := word >> 60
		payload := word & ((1 << 60) - 1)
		switch selector {
		case 0:
			for range 240 {
				if len(out) >= want {
					return out[:want], nil
				}
				out = append(out, 0)
			}
		case 1:
			for range 120 {
				if len(out) >= want {
					return out[:want], nil
				}
				out = append(out, 1)
			}
		default:
			bits, count := selectorBitsCount(selector)
			if bits == 0 || count == 0 {
				return nil, fmt.Errorf("invalid simple8b selector %d", selector)
			}
			mask := uint64((1 << bits) - 1)
			for j := 0; j < count; j++ {
				if len(out) >= want {
					return out[:want], nil
				}
				shift := uint(bits * j)
				out = append(out, (payload>>shift)&mask)
			}
		}
	}
	if len(out) < want {
		return nil, fmt.Errorf("simple8b decode short: got %d want %d", len(out), want)
	}
	return out[:want], nil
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
