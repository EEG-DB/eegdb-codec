package rans

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

var invalid = errors.New("rans: invalid payload or sample range")

type decodeSymbol struct {
	freq, offset uint16
	q            byte
}

type decoder struct {
	lookup              [unit]decodeSymbol
	order, shift, width int
}

// DecodeRange validates the directory but only decodes frames intersecting
// [start,end). The terminal state and all consumed frame lengths are checked.
func DecodeRange[T pcm](data []byte, total, start, end int) ([]T, error) {
	if total <= 0 || total > maxSamples || start < 0 || start > end || end > total || len(data) < header ||
		string(data[:3]) != "RA1" || uint64(total) != uint64(binary.LittleEndian.Uint32(data[4:])) ||
		int(data[3]>>5)+2 != sampleBytes[T]() {
		return nil, invalid
	}
	d := decoder{width: sampleBytes[T](), order: int(data[3]>>4) & 1, shift: int(data[3] & 15)}
	mask := binary.LittleEndian.Uint16(data[8:])
	if mask == 0 {
		return nil, invalid
	}
	data = data[header:]
	var base uint32
	for mask != 0 {
		i := bits.TrailingZeros16(mask)
		mask &= mask - 1
		f := unit - base
		if mask != 0 {
			v, n := binary.Uvarint(data)
			if n <= 0 || n > 2 || v == 0 || v >= uint64(f) {
				return nil, invalid
			}
			data = data[n:]
			f = uint32(v)
		}
		for j := base; j < base+f; j++ {
			d.lookup[j] = decodeSymbol{uint16(f), uint16(j - base), byte(i)}
		}
		base += f
	}
	frames := (total-1)/frameSize + 1
	if frames > len(data)/(2+d.width+4) {
		return nil, invalid
	}
	dir, body := data[:2*frames], data[2*frames:]
	// Reject bad lengths before allocating the requested output.
	size := 0
	for i := 0; i < frames; i++ {
		length := int(binary.LittleEndian.Uint16(dir[2*i:]))
		if length < d.width+4 || length > len(body)-size {
			return nil, invalid
		}
		size += length
	}
	if size != len(body) {
		return nil, invalid
	}
	out := make([]T, end-start)
	for i := 0; i < frames && i*frameSize < end && start < end; i++ {
		length := int(binary.LittleEndian.Uint16(dir[2*i:]))
		begin := i * frameSize
		count := min(frameSize, total-begin)
		if begin+count > start {
			lo, hi := max(0, start-begin), min(count, end-begin)
			if !decodeFrame(&d, body[:length], out[begin+lo-start:begin+hi-start], count, lo) {
				return nil, invalid
			}
		}
		body = body[length:]
	}
	return out, nil
}

func refill(data []byte, pos int, x uint32) (int, uint32) {
	for x < lower {
		if pos >= len(data) {
			return pos, 0
		}
		x = x<<8 | uint32(data[pos])
		pos++
	}
	return pos, x
}

func decodeFrame[T pcm](d *decoder, data []byte, dst []T, count, lo int) bool {
	prev := int32(int16(binary.LittleEndian.Uint16(data)))
	if d.width == 3 {
		prev = int32(binary.LittleEndian.Uint32(data)<<8) >> 8
	}
	x := binary.LittleEndian.Uint32(data[d.width:])
	pos := d.width + 4
	if x < lower || x >= lower<<8 {
		return false
	}
	if lo == 0 {
		dst[0] = T(prev)
	}
	var slope int32
	bound := int32(1) << (8*d.width - 1)
	for i := 1; i < count; i++ {
		s := d.lookup[x&(unit-1)]
		q := uint32(s.q)
		pos, x = refill(data, pos, uint32(s.freq)*(x>>scale)+uint32(s.offset))
		if x == 0 {
			return false
		}
		u := q
		if q == escape {
			u = x & ((1 << half) - 1)
			pos, x = refill(data, pos, x>>half)
			u |= (x & ((1 << half) - 1)) << half
			pos, x = refill(data, pos, x>>half)
			if u>>d.shift < escape {
				return false
			}
		} else if d.shift != 0 {
			u = q<<d.shift | x&((1<<d.shift)-1)
			pos, x = refill(data, pos, x>>d.shift)
		}
		if x == 0 {
			return false
		}
		delta := (int32(u>>1) ^ (-int32(u & 1))) + slope
		value := prev + delta
		if value < -bound || value >= bound {
			return false
		}
		if i >= lo && i-lo < len(dst) {
			dst[i-lo] = T(value)
		}
		prev, slope = value, delta*int32(d.order)
	}
	return x == lower && pos == len(data)
}
