// Package rans codes predictive PCM residuals with a static byte rANS model.
// A chunk shares one empirical distribution. Every 2048 samples the predictor
// and entropy state restart, allowing range reads to skip unrelated frames.
package rans

import (
	"encoding/binary"
	"math"
	"math/bits"
)

const (
	maxSamples = 1 << 20 // same per-chunk bound as Columnar and shared Huffman
	frameSize  = 2048
	scale      = 10
	unit       = 1 << scale
	lower      = 1 << 23
	escape     = 15
	// Both predictor orders on signed 24-bit samples fit in 26 bits
	// after zigzag. Escapes bypass the model in two 13-bit operations.
	half     = 13
	maxShift = 15
	header   = 10
)

type pcm interface{ int16 | int32 }

func sampleBytes[T pcm]() int {
	if _, ok := any(T(0)).(int16); ok {
		return 2
	}
	return 3
}

func zigzag(v int32) uint32 { return uint32(v<<1) ^ uint32(v>>31) }

// Probe a bounded number of triples. Comparing bit widths limits the influence
// of isolated spikes. Target about 8 bins for the central 90% of residuals.
func probe[T pcm](samples []T) (order, shift int) {
	var widths [2][33]int
	var score [2]int
	count := 0
	step := max(1, (len(samples)-2)/128)
	for i := 2; i < len(samples); i += step {
		d := int32(samples[i]) - int32(samples[i-1])
		dd := d - (int32(samples[i-1]) - int32(samples[i-2]))
		a, b := bits.Len32(zigzag(d)), bits.Len32(zigzag(dd))
		widths[0][a]++
		widths[1][b]++
		score[0] += a
		score[1] += b
		count++
	}
	if score[1] < score[0] {
		order = 1
	}
	left := count / 10
	for w := 32; w > 3; w-- {
		left -= widths[order][w]
		if left < 0 {
			return order, w - 3
		}
	}
	return order, 0
}

type symbol struct {
	freq, base            uint32
	reciprocal, precision uint32
}

// EncodeIfSmaller returns nil if the candidate is unsuitable or cannot
// strictly beat the byte budget. A nonpositive limit uses raw PCM size.
func EncodeIfSmaller[T pcm](samples []T, limit int) []byte {
	n := len(samples)
	if n < 256 || n > maxSamples {
		return nil
	}
	width := sampleBytes[T]()
	if limit <= 0 || limit > n*width {
		limit = n * width
	}
	frames := (n-1)/frameSize + 1
	fixed := header + frames*(2+width+4)
	if limit <= fixed {
		return nil
	}
	order, shift := probe(samples)
	// Skip wide noise, or a budget already consumed by bypass bits alone.
	if shift > maxShift || shift >= width*8-2 || int64(n-frames)*int64(shift)/8 >= int64(limit-fixed) {
		return nil
	}

	var hist [escape + 1]uint32
	for start := 0; start < n; start += frameSize {
		part := samples[start:min(start+frameSize, n)]
		prev := int32(part[0])
		if prev < -1<<23 || prev >= 1<<23 {
			return nil
		}
		var slope int32
		for _, v := range part[1:] {
			x := int32(v)
			if x < -1<<23 || x >= 1<<23 {
				return nil
			}
			d := x - prev
			q := zigzag(d-slope) >> shift
			hist[min(q, escape)]++
			prev, slope = x, d*int32(order)
		}
	}
	// RA1, width/order/shift, sample count, symbol mask, then unsigned
	// varint frequencies in symbol order (last frequency is implicit).
	var meta [header + 2*escape]byte
	copy(meta[:], "RA1")
	meta[3] = byte((width-2)<<5 | order<<4 | shift)
	binary.LittleEndian.PutUint32(meta[4:], uint32(n))
	model, modelLen, estimate := normalize(hist, n-frames, shift, meta[:])
	// Ideal coding cost includes warmups, model, directory and escapes.
	// Allow one byte of entropy rounding per restart before pruning.
	estimate += modelLen + fixed - header
	if estimate-frames >= limit {
		return nil
	}
	out := make([]byte, modelLen+2*frames, min(limit, estimate+2*frames))
	copy(out, meta[:modelLen])
	// An escape uses three state transitions. Each can emit at most
	// two bytes before the next symbol, plus a seed and a final state.
	var scratch [frameSize*6 + 8]byte
	for f := 0; f < frames; f++ {
		start := f * frameSize
		frame := encodeFrame(samples[start:min(start+frameSize, n)], width, order, shift, &model, scratch[:])
		if len(frame) >= limit-len(out)-(frames-f-1)*(width+4) {
			return nil
		}
		binary.LittleEndian.PutUint16(out[modelLen+2*f:], uint16(len(frame)))
		out = append(out, frame...)
	}
	return out
}

func normalize(hist [escape + 1]uint32, count, shift int, meta []byte) ([escape + 1]symbol, int, int) {
	var model [escape + 1]symbol
	var mask uint16
	var sum uint32
	peak, last := 0, 0
	for i, h := range hist {
		if h == 0 {
			continue
		}
		if h > hist[peak] {
			peak = i
		}
		last = i
		mask |= 1 << i
		f := max(1, uint32((uint64(h)*unit+uint64(count)/2)/uint64(count)))
		model[i].freq = f
		sum += f
	}
	// The most common symbol has at least 1/16 mass and can absorb
	// every rounding correction without eliminating rare symbols.
	model[peak].freq = model[peak].freq + unit - sum
	binary.LittleEndian.PutUint16(meta[8:], mask)
	at := header
	var base uint32
	cost := float64(count)*float64(shift) + float64(hist[escape])*float64(2*half-shift)
	for i, h := range hist {
		if h == 0 {
			continue
		}
		f := model[i].freq
		model[i].base = base
		// Precompute exact division by f for all states below 2^31.
		// Rounding the reciprocal up adds less than 1/f to state/f.
		p := uint32(31 + bits.Len32(f-1))
		model[i].precision = p
		model[i].reciprocal = uint32((uint64(1)<<p + uint64(f) - 1) / uint64(f))
		base += f
		if i != last {
			at += binary.PutUvarint(meta[at:], uint64(f))
		}
		cost += float64(h) * (scale - math.Log2(float64(f)))
	}
	return model, at, int(cost / 8)
}

// Push uniformly distributed low bits into the same state as the model.
// Byte renormalization keeps lower <= state < lower*256.
func push(buf []byte, pos int, state, v uint32, k int) (int, uint32) {
	for state >= (lower<<8)>>k {
		pos--
		buf[pos] = byte(state)
		state >>= 8
	}
	return pos, state<<k | (v & ((1 << k) - 1))
}

func encodeFrame[T pcm](part []T, width, order, shift int, model *[escape + 1]symbol, buf []byte) []byte {
	pos, state := len(buf), uint32(lower)
	for i := len(part) - 1; i > 0; i-- {
		d := int32(part[i]) - int32(part[i-1])
		if order != 0 && i > 1 {
			d -= int32(part[i-1]) - int32(part[i-2])
		}
		u := zigzag(d)
		q := u >> shift
		if q >= escape {
			q = escape
			pos, state = push(buf, pos, state, u>>half, half)
			pos, state = push(buf, pos, state, u, half)
		} else if shift != 0 {
			pos, state = push(buf, pos, state, u, shift)
		}
		s := model[q]
		for state >= ((lower>>scale)<<8)*s.freq {
			pos--
			buf[pos] = byte(state)
			state >>= 8
		}
		div := uint32(uint64(state) * uint64(s.reciprocal) >> s.precision)
		state += div*(unit-s.freq) + s.base
	}
	pos -= 4
	binary.LittleEndian.PutUint32(buf[pos:], state)
	pos -= width
	for i := 0; i < width; i++ {
		buf[pos+i] = byte(uint32(part[0]) >> (8 * i))
	}
	return buf[pos:]
}
