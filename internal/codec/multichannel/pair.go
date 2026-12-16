package multichannel

import (
	"math"
	"math/bits"
)

// GRRB v2 keeps the 16-byte channel directory entries. A frame contains at
// most 2048 samples, so a Rice stream fits in the low 16 bits of its size.
// Nonzero high bits identify a second parent (index + 1). Only those entries
// split the coefficient field into two signed Q12 words, primary first.
const (
	graphPairVersion     = 2
	graphMaxDependencies = 16 // including the requested channel
)

// Shared ancestors only need to be decoded once. Count distinct dependencies
// in a typical montage, and conservatively bound any higher channel indices.
type graphDeps struct {
	low   uint64
	extra uint16
}

func ownDependency(i int) graphDeps {
	if i >= 64 {
		return graphDeps{extra: 1}
	}
	return graphDeps{low: uint64(1) << i}
}

func (d graphDeps) merge(other graphDeps) graphDeps {
	return graphDeps{low: d.low | other.low, extra: d.extra + other.extra}
}

func (d graphDeps) count() int { return bits.OnesCount64(d.low) + int(d.extra) }

// GraphPair predicts a channel from the two earlier channels A and B
// with respective signed Q12 weights X and Y.
type GraphPair struct {
	A, B int
	X, Y int32
}

// Predict rounds the combined Q12 dot product once. Only encoder-side model
// fitting uses floating point. Decoding is independent of the fitting method.
func (p GraphPair) Predict(a, b int32) int32 {
	product := int64(a)*int64(p.X) + int64(b)*int64(p.Y)
	return roundGraphProduct(product)
}

// ProbeGraphPair fits differences to avoid DC offset bias. Probe at most
// three pairs of shortlisted parents, sending one to exact Rice competition
// only if the joint fit reduces single-reference residual variance by 15%.
func ProbeGraphPair[T ~int16 | ~int32](channels [][]T, ch int, shortlist [graphRiceExactParents]int) (GraphPair, bool) {
	if ch < 2 || ch >= len(channels) || len(channels[ch]) < 64 || shortlist[0] < 0 {
		return GraphPair{}, false
	}
	target := channels[ch]
	refs := [3]int{0, shortlist[0], shortlist[1]}
	var best GraphPair
	bestRatio := .85
	n := min(len(target)-1, graphRiceProbeTransitions)
	// All pairs share the same probe positions and target.
	var probe [graphRiceProbeTransitions]graphTransition
	var zz float64
	for sample := range n {
		j := 1 + sample*(len(target)-2)/(n-1)
		delta := int64(target[j]) - int64(target[j-1])
		probe[sample] = graphTransition{j, delta}
		zz += float64(delta) * float64(delta)
	}
	if zz == 0 {
		return GraphPair{}, false
	}
	for i, a := range refs {
		if a < 0 {
			break
		}
		for _, b := range refs[i+1:] {
			if b < 0 {
				break
			}
			if a >= ch || b >= ch || a == b || len(channels[a]) != len(target) || len(channels[b]) != len(target) {
				continue
			}
			x, y := channels[a], channels[b]
			var xx, xy, yy, xz, yz float64
			for _, t := range probe[:n] {
				j := t.i
				u := float64(x[j]) - float64(x[j-1])
				v := float64(y[j]) - float64(y[j-1])
				z := float64(t.delta)
				xx += u * u
				yy += v * v
				xy += u * v
				xz += u * z
				yz += v * z
			}
			det := xx*yy - xy*xy
			if det <= 1e-6*xx*yy {
				continue
			}
			single := zz - max(xz*xz/xx, yz*yz/yy)
			if single <= 1e-8*zz {
				continue
			}
			cx, cy := (xz*yy-yz*xy)/det, (yz*xx-xz*xy)/det
			ratio := (zz - cx*xz - cy*yz) / single
			if ratio >= bestRatio {
				continue
			}
			qx, qy := math.Round(cx*float64(GraphCoeffOne)), math.Round(cy*float64(GraphCoeffOne))
			if qx == 0 || qy == 0 || qx < math.MinInt16 || qx > math.MaxInt16 || qy < math.MinInt16 || qy > math.MaxInt16 {
				continue
			}
			bestRatio, best = ratio, GraphPair{a, b, int32(qx), int32(qy)}
		}
	}
	return best, best.Y != 0
}
