package deltabp

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
)

// Bounds planner work per tile, independent of recording length.
const maxLookback = 32
const planningStride = 16

// One entry per candidate boundary. Backtracking needs only the length
// of the winning edge and its exact packing parameters.
type edge struct {
	tiles  uint32
	layout deltaLayout
}

// Plan borrows the input until Encode returns. Tiles are candidate cut
// positions, not independently encoded frames.
type Plan[T int16 | int32] struct {
	samples              []T
	stride, header, size int
	path                 []edge
}

func (p Plan[T]) Size() int { return p.size }

func (p Plan[T]) boundary(i int) int {
	return min(len(p.samples), i*p.stride)
}

func (p Plan[T]) Encode() ([]byte, error) {
	if p.size == 0 {
		return nil, fmt.Errorf("empty delta plan")
	}
	if limit := block.DeltaLimit(len(p.samples), p.header == 3); p.size > limit {
		return nil, fmt.Errorf("delta payload exceeds %d bytes", limit)
	}
	last := len(p.path) - 1
	if !p.Segmented() {
		return appendDeltaSegment(nil, p.samples, p.header, p.path[last].layout), nil
	}
	// Write backwards into the exact allocation to avoid reversing the path.
	out := make([]byte, p.size)
	copy(out, segment.Magic)
	pos, count := len(out), 0
	for i := last; i > 0; {
		e := p.path[i]
		j := i - int(e.tiles)
		values := p.samples[p.boundary(j):p.boundary(i)]
		pos -= 4 + e.layout.size(len(values), p.header)
		binary.LittleEndian.PutUint32(out[pos:], uint32(len(values)))
		appendDeltaSegment(out[pos+4:pos+4], values, p.header, e.layout)
		count++
		i = j
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(count))
	return out, nil
}

// Analyze prices segment headers, bit widths, and byte padding. The
// search always includes the full chunk, even when it spans many tiles.
func Analyze[T int16 | int32](x []T, plan *Plan[T]) int {
	return analyze(x, planningStride, maxLookback, plan)
}

func (p Plan[T]) Segmented() bool {
	last := len(p.path) - 1
	return last > 0 && int(p.path[last].tiles) != last
}

// Uniform is a secondary-compression candidate. Regular boundaries can
// preserve repetition that is invisible to the bit-width objective.
func Uniform[T int16 | int32](x []T, frameSamples int) ([]byte, error) {
	var p Plan[T]
	analyze(x, frameSamples, 1, &p)
	return p.Encode()
}

// EncodeFast uses a coarser grid to keep flush planning cheap.
func EncodeFast[T int16 | int32](x []T) ([]byte, error) {
	var p Plan[T]
	analyze(x, 64, 8, &p)
	return p.Encode()
}

func analyze[T int16 | int32](x []T, stride, depth int, plan *Plan[T]) int {
	if plan != nil {
		*plan = Plan[T]{}
	}
	if len(x) == 0 {
		return 0
	}
	if stride <= 0 {
		stride = segment.FallbackSamples
	}
	p := Plan[T]{samples: x, header: 3, stride: stride}
	if _, ok := any(x).([]int32); ok {
		p.header = 5
	}
	tiles := 1 + (len(x)-1)/stride
	allowLong := depth > 1 && tiles > depth
	if plan != nil {
		p.path = make([]edge, tiles+1)
	}
	// The first segment pays for the EDBS header. A single unframed
	// segment is priced separately on the edge covering the entire input.
	var cost [maxLookback + 1]int
	cost[0] = 8
	type stats struct {
		zigzag, raw uint64
		start       int
	}
	var history [maxLookback]stats
	// Keep extending the winning run even after its start leaves the
	// local search. Also retain the entire input as a no-split candidate.
	var run, whole stats
	var runTiles, runCost int
	for i := 1; i <= tiles; i++ {
		end := p.boundary(i)
		start := p.boundary(i - 1)
		z, r := deltaStats(x[start:end])
		// A preceding tile always includes its right-hand bridge when
		// merged. Store it once instead of rereading samples on each edge.
		var bridge, rawBridge uint64
		if i > 1 {
			diff := int64(x[start]) - int64(x[start-1])
			bridge, rawBridge = uint64(diff<<1^diff>>63), uint64(diff)
			prev := &history[(i-2)%len(history)]
			prev.zigzag |= bridge
			prev.raw |= rawBridge
		}
		history[(i-1)%len(history)] = stats{z, r, start}
		best := math.MaxInt
		var winner edge
		var next stats
		var nextCost int
		consider := func(span stats, count, base int) {
			n := end - span.start
			// An odd delta rules out a common shift. This is the usual
			// case for the many overlapping edges of an integer waveform.
			layout := deltaLayout{width: byte(bits.Len64(span.zigzag))}
			if span.raw != 0 && span.raw&1 == 0 {
				layout = layoutFromStats(n, span.zigzag, span.raw)
			}
			size := layout.size(n, p.header)
			if count != i || i != tiles {
				size += 4 + base
			}
			if size <= best {
				best = size
				winner = edge{uint32(count), layout}
				next, nextCost = span, base
			}
		}
		if allowLong {
			whole.zigzag |= z | bridge
			whole.raw |= r | rawBridge
			if runTiles >= depth {
				run.zigzag |= z | bridge
				run.raw |= r | rawBridge
				consider(run, runTiles+1, runCost)
			}
		}
		for j := i - 1; j >= max(0, i-depth); j-- {
			if j < i-1 {
				h := history[j%len(history)]
				z |= h.zigzag
				r |= h.raw
				start = h.start
			}
			consider(stats{z, r, start}, i-j, cost[j%len(cost)])
		}
		if i == tiles && allowLong {
			consider(whole, i, 8)
		}
		run, runCost, runTiles = next, nextCost, int(winner.tiles)
		cost[i%len(cost)] = best
		if plan != nil {
			p.path[i] = winner
		}
	}
	p.size = cost[tiles%len(cost)]
	if plan != nil {
		*plan = p
	}
	return p.size
}
