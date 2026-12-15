package adaptivepcm

import (
	"fmt"
	"math/bits"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
)

const (
	frameWavelet  = 4
	frameAdaptive = 5
)

// lift53 splits even and odd samples using symmetric extension. Integer
// rounding is part of the transform and is reversed in the opposite order.
func lift53(x, tmp []int32, inverse bool) {
	if len(x) < 2 {
		return
	}
	low := (len(x) + 1) / 2
	a, b := tmp[:low], tmp[low:len(x)]
	if inverse {
		copy(tmp, x)
	} else {
		for i := range a {
			a[i] = x[2*i]
		}
		for i := range b {
			b[i] = x[2*i+1] - ((a[i] + a[min(i+1, low-1)]) >> 1)
		}
	}
	for i := range a {
		u := (b[max(i-1, 0)] + b[min(i, len(b)-1)] + 2) >> 2
		if inverse {
			a[i] -= u
		} else {
			a[i] += u
		}
	}
	if !inverse {
		copy(x, tmp)
		return
	}
	for i := range a {
		x[2*i] = a[i]
	}
	for i := range b {
		x[2*i+1] = b[i] + ((a[i] + a[min(i+1, low-1)]) >> 1)
	}
}

// Four-tap normalized LMS on first differences. Both sides use reconstructed
// samples and bounded Q14 weights, reset at each independent frame.
type predictor struct {
	prev          int64
	delta, weight [4]int64
}

func (p *predictor) predict() int64 {
	var sum int64
	for i, v := range p.delta {
		sum += v * p.weight[i]
	}
	return min(int64(32767), max(int64(-32768), p.prev+((sum+8192)>>14)))
}
func (p *predictor) update(x, err int64) {
	energy := int64(256)
	for _, v := range p.delta {
		energy += v * v
	}
	// Step 1/32. Divide once and retain 16 fractional guard bits.
	gain := (err << 25) / energy
	for i, v := range p.delta {
		p.weight[i] = max(-32768, min(32768, p.weight[i]+((gain*v+32768)>>16)))
	}
	copy(p.delta[1:], p.delta[:3])
	p.delta[0], p.prev = x-p.prev, x
}

type archivePlan struct {
	kind uint8
	k    [3]uint8
	size int
}

// Each subband has its own Rice parameter. The adaptive predictor uses a
// causal moving mean of folded residuals, initialized from the frame k.
func planArchive(x []int16, kind uint8, fold []uint64, shifts []uint8) archivePlan {
	var p archivePlan
	p.kind = kind
	n := len(x)
	if kind == frameWavelet {
		var data, tmp [maxFrameSamples]int32
		for i, v := range x {
			data[i] = int32(v)
		}
		half, quarter := (n+1)/2, (n+3)/4
		lift53(data[:n], tmp[:], false)
		lift53(data[:half], tmp[:], false)
		for i := quarter - 1; i > 0; i-- {
			data[i] -= data[i-1]
		}
		for i, v := range data[:n] {
			fold[i] = uint64(int64(v<<1) ^ int64(v>>31))
		}
		start := 0
		for band, end := range []int{quarter, half, n} {
			k, _ := rice.PartitionCost(fold[start:end], 20, ^uint64(0))
			p.k[band] = k
			for i := start; i < end; i++ {
				shifts[i] = k
			}
			start = end
		}
		p.size = 3
	} else {
		var model predictor
		var sum uint64
		for i, v := range x {
			err := int64(v) - model.predict()
			model.update(int64(v), err)
			fold[i] = uint64(err<<1 ^ err>>63)
			sum += fold[i]
		}
		p.k[0] = meanShift(sum / uint64(n))
		avg := uint64(46) << p.k[0]
		for i, v := range fold[:n] {
			shifts[i] = meanShift(avg >> 5)
			avg += v - ((avg + 16) >> 5)
		}
		p.size = 1
	}
	cost := 0
	for i, u := range fold[:n] {
		cost += int(u>>shifts[i]) + 1 + int(shifts[i])
	}
	p.size += (cost + 7) / 8
	return p
}

func meanShift(v uint64) uint8 { return uint8(bits.Len64(v|1) - 1) }

func (p archivePlan) emit(fold []uint64, shifts []uint8) frameCandidate {
	data := make([]byte, p.size)
	header := 1
	if p.kind == frameWavelet {
		header = 3
	}
	copy(data, p.k[:header])
	pos := 8 * header
	for i, u := range fold {
		k := shifts[i]
		pos += int(u >> k)
		word := 1 | ((u & ((1 << k) - 1)) << 1)
		byteIndex := pos / 8
		word <<= pos % 8
		for word != 0 {
			data[byteIndex] |= byte(word)
			byteIndex++
			word >>= 8
		}
		pos += 1 + int(k)
	}
	return frameCandidate{kind: p.kind, payload: data}
}

// ArchiveInt16IfSmaller competes against a complete, already encoded chunk.
// No candidate bytes are emitted for a frame that exceeds the remaining budget.
func ArchiveInt16IfSmaller(samples []int16, limit int) []byte {
	if len(samples) < minFrameSamples || limit <= headerSize {
		return nil
	}
	frames := (len(samples) + maxFrameSamples - 1) / maxFrameSamples
	width := (len(samples) + frames - 1) / frames
	out := newContainer(magic16, len(samples), frames)
	var u, v [maxFrameSamples]uint64
	var k, l [maxFrameSamples]uint8
	for len(samples) > 0 {
		n := min(width, len(samples))
		a := planArchive(samples[:n], frameAdaptive, u[:], k[:])
		b := planArchive(samples[:n], frameWavelet, v[:], l[:])
		if len(out)+frameHeaderSize+min(a.size, b.size) >= limit {
			return nil
		}
		if a.size <= b.size {
			out = appendFrame(out, a.emit(u[:n], k[:n]), n)
		} else {
			out = appendFrame(out, b.emit(v[:n], l[:n]), n)
		}
		samples = samples[n:]
	}
	return out
}

func decodeArchive(data []byte, kind uint8, n int) ([]int32, error) {
	header := 1
	if kind == frameWavelet {
		header = 3
	}
	if n < 1 || n > maxFrameSamples || len(data) <= header {
		return nil, fmt.Errorf("adaptive pcm: invalid archive frame")
	}
	for _, k := range data[:header] {
		if k > 20 {
			return nil, fmt.Errorf("adaptive pcm: invalid Rice parameter")
		}
	}
	r := rice.NewBitReader(data[header:])
	used := 0
	out := make([]int32, n)
	half, quarter := (n+1)/2, (n+3)/4
	var model predictor
	avg := uint64(46) << data[0]
	for i := range out {
		k := meanShift(avg >> 5)
		if kind == frameWavelet {
			switch {
			case i < quarter:
				k = data[0]
			case i < half:
				k = data[1]
			default:
				k = data[2]
			}
		}
		u, err := r.ReadCode(k)
		if err != nil || u >= 1<<21 {
			return nil, fmt.Errorf("adaptive pcm: invalid residual")
		}
		used += int(u>>k) + 1 + int(k)
		v := int64(u>>1) ^ -int64(u&1)
		if kind == frameAdaptive {
			x := model.predict() + v
			if x < -32768 || x > 32767 {
				return nil, fmt.Errorf("adaptive pcm: invalid prediction")
			}
			model.update(x, v)
			avg += u - ((avg + 16) >> 5)
			v = x
		} else if i > 0 && i < quarter {
			v += int64(out[i-1])
			if v < -1<<20 || v >= 1<<20 {
				return nil, fmt.Errorf("adaptive pcm: invalid low band")
			}
		}
		out[i] = int32(v)
	}
	if (used+7)/8 != len(data)-header || (used%8 != 0 && data[len(data)-1]>>(used%8) != 0) {
		return nil, fmt.Errorf("adaptive pcm: invalid archive padding")
	}
	if kind == frameWavelet {
		var tmp [maxFrameSamples]int32
		lift53(out[:half], tmp[:], true)
		lift53(out, tmp[:], true)
	}
	return out, nil
}
