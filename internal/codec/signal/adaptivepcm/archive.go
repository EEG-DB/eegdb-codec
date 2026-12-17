package adaptivepcm

import (
	"fmt"
	"math"
	"math/bits"
	"sync"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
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
	sum := p.delta[0]*p.weight[0] + p.delta[1]*p.weight[1] +
		p.delta[2]*p.weight[2] + p.delta[3]*p.weight[3]
	return min(int64(32767), max(int64(-32768), p.prev+((sum+8192)>>14)))
}

func adjustWeight(weight, gain, delta int64) int64 {
	return max(-32768, min(32768, weight+((gain*delta+32768)>>16)))
}

func (p *predictor) update(x, err int64) {
	a, b, c, d := p.delta[0], p.delta[1], p.delta[2], p.delta[3]
	energy := 256 + a*a + b*b + c*c + d*d
	// Step 1/32. Divide once and retain 16 fractional guard bits.
	gain := (err << 25) / energy
	p.weight[0] = adjustWeight(p.weight[0], gain, a)
	p.weight[1] = adjustWeight(p.weight[1], gain, b)
	p.weight[2] = adjustWeight(p.weight[2], gain, c)
	p.weight[3] = adjustWeight(p.weight[3], gain, d)
	p.delta = [4]int64{x - p.prev, a, b, c}
	p.prev = x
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
	cost := 0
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
			k, bandCost := rice.PartitionCost(fold[start:end], 20, ^uint64(0))
			cost += int(bandCost)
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
			cost += int(v>>shifts[i]) + 1 + int(shifts[i])
			avg += v - ((avg + 16) >> 5)
		}
		p.size = 1
	}
	p.size += (cost + 7) / 8
	return p
}

func meanShift(v uint64) uint8 { return uint8(bits.Len64(v|1) - 1) }

func (p archivePlan) appendTo(out []byte, fold []uint64, shifts []uint8) []byte {
	out = appendFrameHeader(out, p.kind, len(fold), p.size)
	start := len(out)
	out = append(out, make([]byte, p.size)...)
	data := out[start:]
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
	return out
}

// Reuse only bounded work buffers. Results are detached from the scratch
// before the next chunk, including when the caller retains a previous winner.
type archiveScratch struct {
	encoder rice.Encoder
	u, v    [maxFrameSamples]uint64
	k, l    [maxFrameSamples]uint8
	out     []byte
}

var archivePool = sync.Pool{New: func() any { return new(archiveScratch) }}

// Avoid repeating the complete fixed Rice search on stationary chunks.
// Probe four runs of adjacent differences per frame. Sparse plateaus and
// changes in slope or curvature make the extra local competition worthwhile.
func shouldMixFrames(samples []int16, frames int) bool {
	if frames < 2 {
		return false
	}
	var low, high, low2, high2 int64
	const span = 32
	for left := frames; left > 0; left-- {
		n := (len(samples)-1)/left + 1
		var first, second int64
		for j := 0; j < 4; j++ {
			start := j * (n - span) / 3
			x := samples[start : start+span]
			prev := int64(x[1]) - int64(x[0])
			for i := 2; i < len(x); i++ {
				d := int64(x[i]) - int64(x[i-1])
				first += max(d, -d)
				second += max(d-prev, prev-d)
				prev = d
			}
		}
		if left == frames {
			low, high, low2, high2 = first, first, second, second
		} else {
			low, high = min(low, first), max(high, first)
			low2, high2 = min(low2, second), max(high2, second)
		}
		if low == 0 || 2*high > 3*low || 2*high2 > 3*low2 {
			return true
		}
		samples = samples[n:]
	}
	return false
}

// ArchiveInt16IfSmaller competes against a complete, already encoded chunk.
// No candidate bytes are emitted for a frame that exceeds the remaining budget.
func ArchiveInt16IfSmaller(samples []int16, limit int) []byte {
	if len(samples) < minFrameSamples || limit <= headerSize {
		return nil
	}
	frames := (len(samples)-1)/maxFrameSamples + 1
	// With evenly sized frames of at least 256 samples the minimum
	// representation is a constant Delta frame (seed + zero width).
	const minBytes = frameHeaderSize + 3
	if (limit-headerSize-1)/minBytes < frames {
		return nil
	}
	mix := shouldMixFrames(samples, frames)
	if !mix && limit <= headerSize+frames*(frameHeaderSize+1)+(len(samples)+7)/8 {
		return nil
	}
	work := archivePool.Get().(*archiveScratch)
	out := initContainer(work.out, magic16, len(samples), frames)
	defer func() {
		work.out = nil
		if cap(out) <= 1<<16 {
			work.out = out[:0]
		}
		archivePool.Put(work)
	}()
	tryWavelet := true
	for left := frames; left > 0; left-- {
		n := (len(samples)-1)/left + 1
		part := samples[:n]
		samples = samples[n:]
		budget := limit - len(out) - frameHeaderSize - (left-1)*minBytes
		if budget <= 3 {
			return nil
		}
		// Both archive methods need a stop bit per sample. Only Delta or
		// patched Delta can still win on constant or very sparse data.
		if budget <= 1+(n+7)/8 {
			if !mix {
				return nil
			}
			frame, err := basicFrame(part, 2, 17, work.encoder.EncodeInt16IfSmaller, deltabp.DeltaBitPackCompress, budget)
			if err != nil || frame.payload == nil {
				return nil
			}
			out = appendFrame(out, frame, n)
			continue
		}
		a := planArchive(part, frameAdaptive, work.u[:n], work.k[:n])
		// If lifting lost by a clear margin, spend the next few frames
		// on the predictive candidates. Recheck at least every four frames
		// and reset the decision on each new chunk.
		b := archivePlan{size: math.MaxInt}
		if tryWavelet || (frames-left)%4 == 0 {
			b = planArchive(part, frameWavelet, work.v[:n], work.l[:n])
			tryWavelet = b.size <= a.size+a.size/20
		}
		// Scalar candidates already compete on a single frame. In a
		// multi-frame stream a local artifact or plateau can change the
		// best family, so allow all five existing frame types to mix.
		if mix {
			frame, err := basicFrame(part, 2, 17, work.encoder.EncodeInt16IfSmaller, deltabp.DeltaBitPackCompress, min(budget, a.size, b.size))
			if err == nil && frame.payload != nil {
				out = appendFrame(out, frame, n)
				continue
			}
		}
		if min(a.size, b.size) >= budget {
			return nil
		}
		if a.size <= b.size {
			out = a.appendTo(out, work.u[:n], work.k[:n])
		} else {
			out = b.appendTo(out, work.v[:n], work.l[:n])
		}
	}
	return append([]byte(nil), out...)
}

func decodeArchiveInto(dst []int16, data []byte, kind uint8, n, lo int) error {
	header := 1
	if kind == frameWavelet {
		header = 3
	}
	if n < 1 || n > maxFrameSamples || len(data) <= header {
		return fmt.Errorf("adaptive pcm: invalid archive frame")
	}
	for _, k := range data[:header] {
		if k > 20 {
			return fmt.Errorf("adaptive pcm: invalid Rice parameter")
		}
	}
	r := rice.NewBitReader(data[header:])
	used := 0
	var wave [maxFrameSamples]int32
	out := wave[:n]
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
			return fmt.Errorf("adaptive pcm: invalid residual")
		}
		used += int(u>>k) + 1 + int(k)
		v := int64(u>>1) ^ -int64(u&1)
		if kind == frameAdaptive {
			x := model.predict() + v
			if x < -32768 || x > 32767 {
				return fmt.Errorf("adaptive pcm: invalid prediction")
			}
			model.update(x, v)
			avg += u - ((avg + 16) >> 5)
			if i >= lo && i < lo+len(dst) {
				dst[i-lo] = int16(x)
			}
			continue
		}
		if i > 0 && i < quarter {
			v += int64(out[i-1])
			if v < -1<<20 || v >= 1<<20 {
				return fmt.Errorf("adaptive pcm: invalid low band")
			}
		}
		out[i] = int32(v)
	}
	if (used+7)/8 != len(data)-header || (used%8 != 0 && data[len(data)-1]>>(used%8) != 0) {
		return fmt.Errorf("adaptive pcm: invalid archive padding")
	}
	if kind == frameWavelet {
		var tmp [maxFrameSamples]int32
		lift53(out[:half], tmp[:], true)
		lift53(out, tmp[:], true)
		for i, v := range out[lo : lo+len(dst)] {
			if int32(int16(v)) != v {
				return fmt.Errorf("adaptive pcm: int16 overflow")
			}
			dst[i] = int16(v)
		}
	}
	return nil
}
