package columnar

import (
	"encoding/binary"
	"errors"
	"math/bits"
	"sync"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
)

// Mode 4 preserves order. A local dictionary translates irregular ADC
// levels to consecutive integers before inter-sample prediction.
const rankedMode = 4
const maxLevels = 4096

type rankWork struct {
	used    [1024]uint64
	before  [1024]uint16
	levels  [maxLevels]int32
	ranks   []int16
	encoder rice.Encoder
}

var rankPool = sync.Pool{New: func() any { return new(rankWork) }}

// RankedIfSmaller admits sparse alphabets in a span of at most 65536
// codes. The span is relative, so INT24 channels can also use this path.
func RankedIfSmaller[T ~int16 | ~int32](x []T, limit int) []byte {
	if len(x) < 256 || len(x) > MaxSamples || limit <= 16 {
		return nil
	}
	// A few transitions of one or two ADC units are common on dense
	// waveforms, where rank remapping seldom repays the directory.
	small := 0
	for j := 0; j < 64; j++ {
		i := j * (len(x) - 1) / 64
		diff := int32(x[i+1]) - int32(x[i])
		if diff != 0 && diff >= -3 && diff <= 3 {
			small++
			if small >= 6 {
				return nil
			}
		}
	}
	lo, hi := int32(x[0]), int32(x[0])
	for _, v := range x {
		lo = min(lo, int32(v))
		hi = max(hi, int32(v))
	}
	if lo < -(1<<23) || hi >= 1<<23 || hi-lo <= 32 || hi-lo > 65535 {
		return nil
	}
	w := rankPool.Get().(*rankWork)
	if len(x) <= 32768 {
		defer rankPool.Put(w)
	}
	words := w.used[:1+((hi-lo)>>6)]
	clear(words)
	for _, v := range x {
		i := uint32(int32(v) - lo)
		words[i>>6] |= uint64(1) << (i & 63)
	}
	count := 0
	minGap := uint32(65536)
	for i, word := range words {
		w.before[i] = uint16(count)
		for ; word != 0; word &= word - 1 {
			if count >= min(maxLevels, len(x)/3) {
				return nil
			}
			v := lo + int32(i*64+bits.TrailingZeros64(word))
			if count > 0 {
				minGap = min(minGap, uint32(v-w.levels[count-1]))
			}
			w.levels[count] = v
			count++
		}
	}
	if count < 2 || int(hi-lo) < 2*(count-1) {
		return nil
	}
	// Most gaps in a rescaled ADC alphabet differ by only one unit.
	// Store gaps 0..2 above the minimum in two bits and escape the rest.
	out := make([]byte, 2, 16+count/2)
	out[0], out[1] = 1, rankedMode
	out = binary.AppendUvarint(out, uint64(count))
	out = binary.AppendUvarint(out, mapped(lo))
	out = binary.AppendUvarint(out, uint64(minGap))
	base := len(out)
	out = append(out, make([]byte, (count-1+3)/4)...)
	for i := 0; i < count-1; i++ {
		excess := uint32(w.levels[i+1]-w.levels[i]) - minGap
		out[base+i/4] |= byte(min(excess, 3)) << uint((i%4)*2)
		if excess >= 3 {
			out = binary.AppendUvarint(out, uint64(excess-3))
		}
	}
	if len(out)+12 >= limit {
		return nil
	}
	if cap(w.ranks) < len(x) {
		w.ranks = make([]int16, len(x))
	}
	ranks := w.ranks[:len(x)]
	for j, v := range x {
		key := uint32(int32(v) - lo)
		mask := (uint64(1) << (key & 63)) - 1
		ranks[j] = int16(w.before[key>>6]) + int16(bits.OnesCount64(words[key>>6]&mask))
	}
	payload, err := w.encoder.EncodeInt16IfSmaller(ranks, limit-len(out))
	if err != nil || len(payload) == 0 || len(out)+len(payload) >= limit {
		return nil
	}
	return append(out, payload...)
}

var errRank = errors.New("invalid ranked PCM dictionary or index")

// ParseRanked separates the dictionary from its embedded Rice stream.
func ParseRanked(data []byte, n, sampleBits int) ([]int32, []byte, error) {
	if len(data) < 2 || data[0] != 1 || data[1] != rankedMode || n < 1 || n > MaxSamples || (sampleBits != 16 && sampleBits != 24) {
		return nil, nil, errRank
	}
	data = data[2:]
	read := func() uint64 {
		v, k := binary.Uvarint(data)
		if k < 1 {
			return ^uint64(0)
		}
		data = data[k:]
		return v
	}
	size, first, gap := read(), read(), read()
	if size < 2 || size > maxLevels || size > uint64(n) || first > 1<<24-1 || gap == 0 || gap > 65535 {
		return nil, nil, errRank
	}
	tagBytes := (int(size) - 1 + 3) / 4
	if len(data) < tagBytes {
		return nil, nil, errRank
	}
	tags := data[:tagBytes]
	data = data[tagBytes:]
	if extra := (size - 1) % 4; extra != 0 && tags[len(tags)-1]>>(2*extra) != 0 {
		return nil, nil, errRank
	}
	levels := make([]int32, int(size))
	levels[0] = unmapped(first)
	if levels[0] < -(1 << (sampleBits - 1)) {
		return nil, nil, errRank
	}
	for i := 0; i < len(levels)-1; i++ {
		step := uint64(tags[i/4] >> uint((i%4)*2) & 3)
		if step == 3 {
			extra := read()
			if extra > 65535 {
				return nil, nil, errRank
			}
			step += extra
		}
		v := levels[i] + int32(step+gap)
		if v >= 1<<(sampleBits-1) || v-levels[0] > 65535 {
			return nil, nil, errRank
		}
		levels[i+1] = v
	}
	return levels, data, nil
}

// IsRanked identifies the ordered dictionary representation.
func IsRanked(data []byte) bool { return len(data) >= 2 && data[0] == 1 && data[1] == rankedMode }

// ExpandRanks reuses the caller-owned range buffer.
func ExpandRanks[T int16 | int32](levels []int32, ranks []T) ([]T, error) {
	for i, r := range ranks {
		if r < 0 || int(r) >= len(levels) {
			return nil, errRank
		}
		ranks[i] = T(levels[r])
	}
	return ranks, nil
}

func decodeRanked[T int16 | int32](data []byte, n, start, end, bits int) ([]T, error) {
	levels, payload, err := ParseRanked(data, n, bits)
	if err != nil {
		return nil, err
	}
	ranks, err := rice.DecodeRangeInto[T](nil, payload, n, start, end)
	if err != nil {
		return nil, err
	}
	return ExpandRanks(levels, ranks)
}
