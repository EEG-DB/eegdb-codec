package strategy

import (
	"math"
	"math/bits"
	"slices"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/segment"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// JointSegment is one independently decodable interval in an experimental plan.
type JointSegment struct {
	Start, End int
	Payload    []byte
	Algo       wire.Algo
}

// JointPlan compares one full-window encoding with a bounded joint search of
// boundaries and encoder families. A non-split result is always available.
type JointPlan struct {
	Segments       []JointSegment
	BaselineBytes  int
	PlannedBytes   int
	CandidateCount int
}

// JointOptions bounds the experimental search. SegmentOverhead is charged for
// each segment, including the first, and must include the eventual directory
// cost if the caller persists the plan. SafetyBytes is a strict improvement
// margin before a split can replace the baseline.
type JointOptions struct {
	ProbeSamples         int
	MaxBoundaries        int
	MaxSegments          int
	SegmentOverheadBytes int
	SafetyBytes          int
	CPUWeightBytes       int
}

func (o JointOptions) normalized() JointOptions {
	if o.ProbeSamples <= 0 {
		o.ProbeSamples = 256
	}
	if o.MaxBoundaries <= 0 {
		o.MaxBoundaries = 6
	} else if o.MaxBoundaries > 8 {
		o.MaxBoundaries = 8
	}
	if o.MaxSegments <= 0 || o.MaxSegments > 4 {
		o.MaxSegments = 3
	}
	if o.SegmentOverheadBytes <= 0 {
		o.SegmentOverheadBytes = 24
	}
	if o.SafetyBytes <= 0 {
		o.SafetyBytes = 64
	}
	if o.CPUWeightBytes < 0 {
		o.CPUWeightBytes = 0
	}
	return o
}

func PlanJointInt16(samples []int16, sampleRate, durationSec float64, options JointOptions) (JointPlan, error) {
	return planJoint(samples, sampleRate, durationSec, options, 2,
		func(part []int16) ([]byte, wire.Algo, error) {
			return EncodeInt16(part, block.BlockCodecSmallest, sampleRate, durationSec)
		},
		func(part []int16, algo wire.Algo) ([]byte, wire.Algo, error) {
			return EncodeInt16Preferred(part, algo, sampleRate, durationSec)
		},
	)
}

func PlanJointInt24(samples []int32, sampleRate, durationSec float64, options JointOptions) (JointPlan, error) {
	return planJoint(samples, sampleRate, durationSec, options, 3,
		func(part []int32) ([]byte, wire.Algo, error) {
			return EncodeInt32(part, block.BlockCodecSmallest, sampleRate, durationSec)
		},
		func(part []int32, algo wire.Algo) ([]byte, wire.Algo, error) {
			return EncodeInt32Preferred(part, algo, sampleRate, durationSec)
		},
	)
}

type jointSample interface{ ~int16 | ~int32 }

func planJoint[T jointSample](samples []T, sampleRate, durationSec float64, options JointOptions, sampleBytes int,
	baselineEncode func([]T) ([]byte, wire.Algo, error),
	preferredEncode func([]T, wire.Algo) ([]byte, wire.Algo, error),
) (JointPlan, error) {
	options = options.normalized()
	baseline, baselineAlgo, err := baselineEncode(samples)
	if err != nil {
		return JointPlan{}, err
	}
	result := JointPlan{Segments: []JointSegment{{Start: 0, End: len(samples), Payload: baseline, Algo: baselineAlgo}}, BaselineBytes: len(baseline) + options.SegmentOverheadBytes, PlannedBytes: len(baseline) + options.SegmentOverheadBytes}
	if len(samples) < 2 {
		return result, nil
	}
	minSamples := max(512, segment.SamplesForRate(sampleRate, 1))
	points := jointBoundaries(samples, options.ProbeSamples, options.MaxBoundaries, minSamples)
	result.CandidateCount = len(points) - 2
	if len(points) < 3 {
		return result, nil
	}

	// A small DAG: an edge is an interval encoded by its cheapest estimated
	// family. The selected route can change family at any candidate boundary.
	type edge struct {
		bytes int
		algo  wire.Algo
		valid bool
	}
	edges := make([][]edge, len(points))
	for i := range edges {
		edges[i] = make([]edge, len(points))
	}
	segmentSamples := segment.SamplesForRate(sampleRate, durationSec)
	for i := 0; i < len(points)-1; i++ {
		for j := i + 1; j < len(points); j++ {
			count := points[j] - points[i]
			if count < minSamples {
				continue
			}
			part := samples[points[i]:points[j]]
			profile := profileValuesForMode(part, segmentSamples, sampleBytes, SelectionBalanced)
			var estimates []payloadEstimate
			if sampleBytes == 2 {
				estimates = estimateInt16Candidates(profile, count, segmentSamples)
			} else {
				estimates = estimateInt32Candidates(profile, count, segmentSamples)
			}
			if count >= minPredictiveSamples {
				// Keep LPC's existing internal partitioning; this estimate only
				// compares its outer interval with other encoder families.
				partitions := lpcrice.PartitionCount(part)
				estimates = append(estimates, payloadEstimate{algo: wire.AlgoLPCRice, bytes: estimateLPCPayload(profile, count, partitions)})
			}
			best := edge{bytes: math.MaxInt}
			for _, estimate := range estimates {
				switch estimate.algo {
				case wire.AlgoNone, wire.AlgoDeltaBitPack, wire.AlgoPredictiveRice, wire.AlgoLPCRice, wire.AlgoAdaptivePCM, wire.AlgoFrameBitPack:
				default:
					continue
				}
				cpuPenalty := saturatingMultiply(candidateCost(estimate.algo), options.CPUWeightBytes)
				if cpuPenalty > math.MaxInt-options.SegmentOverheadBytes {
					continue
				}
				penalty := options.SegmentOverheadBytes + cpuPenalty
				if estimate.bytes > math.MaxInt-penalty {
					continue
				}
				cost := estimate.bytes + penalty
				if cost < best.bytes {
					best = edge{bytes: cost, algo: estimate.algo, valid: true}
				}
			}
			edges[i][j] = best
		}
	}
	maxSegments := min(options.MaxSegments, len(points)-1)
	type state struct {
		cost, prev int
		valid      bool
	}
	dp := make([][]state, maxSegments+1)
	for k := range dp {
		dp[k] = make([]state, len(points))
	}
	dp[0][0] = state{valid: true}
	for k := 1; k <= maxSegments; k++ {
		for j := 1; j < len(points); j++ {
			for i := 0; i < j; i++ {
				if !dp[k-1][i].valid || !edges[i][j].valid {
					continue
				}
				if edges[i][j].bytes > math.MaxInt-dp[k-1][i].cost {
					continue
				}
				cost := dp[k-1][i].cost + edges[i][j].bytes
				if !dp[k][j].valid || cost < dp[k][j].cost {
					dp[k][j] = state{cost: cost, prev: i, valid: true}
				}
			}
		}
	}
	bestK, bestCost := 0, math.MaxInt
	for k := 2; k <= maxSegments; k++ {
		if dp[k][len(points)-1].valid && dp[k][len(points)-1].cost < bestCost {
			bestK, bestCost = k, dp[k][len(points)-1].cost
		}
	}
	if bestK == 0 {
		return result, nil
	}
	if bestCost >= result.BaselineBytes-options.SafetyBytes {
		return result, nil
	}
	// The estimates only rank paths. A strict full-window comparison using
	// actual bytes decides whether the selected split may be returned.
	selected := make([]JointSegment, bestK)
	j := len(points) - 1
	for k := bestK; k > 0; k-- {
		i := dp[k][j].prev
		selected[k-1] = JointSegment{Start: points[i], End: points[j], Algo: edges[i][j].algo}
		j = i
	}
	actualBytes := 0
	for i := range selected {
		encoded, algo, encodeErr := preferredEncode(samples[selected[i].Start:selected[i].End], selected[i].Algo)
		if encodeErr != nil {
			return result, nil
		}
		selected[i].Payload, selected[i].Algo = encoded, algo
		actualBytes += len(encoded) + options.SegmentOverheadBytes
	}
	if actualBytes+options.SafetyBytes >= result.BaselineBytes {
		return result, nil
	}
	result.Segments, result.PlannedBytes = selected, actualBytes
	return result, nil
}

// jointBoundaries uses local delta and second-difference bit widths. It
// generates a shared boundary set before any encoder is selected.
func jointBoundaries[T jointSample](samples []T, probe, limit, minSamples int) []int {
	count := len(samples)
	type feature struct{ delta, second float64 }
	features := make([]feature, 0, (count+probe-1)/probe)
	for start := 0; start < count; start += probe {
		end := min(count, start+probe)
		var delta, second int
		for i := start + 2; i < end; i++ {
			a, b, c := int64(samples[i-2]), int64(samples[i-1]), int64(samples[i])
			delta += bits.Len64(uint64(absJoint(c - b)))
			second += bits.Len64(uint64(absJoint(c - 2*b + a)))
		}
		denom := float64(max(1, end-start-2))
		features = append(features, feature{float64(delta) / denom, float64(second) / denom})
	}
	type candidate struct {
		point int
		score float64
	}
	var candidates []candidate
	for i := 1; i < len(features); i++ {
		point := i * probe
		if point < minSamples || count-point < minSamples {
			continue
		}
		score := math.Abs(features[i].delta-features[i-1].delta) + math.Abs(features[i].second-features[i-1].second)
		if score >= 0.75 {
			candidates = append(candidates, candidate{point, score})
		}
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return a.point - b.point
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	points := []int{0, count}
	for _, candidate := range candidates {
		points = append(points, candidate.point)
	}
	slices.Sort(points)
	return points
}

func absJoint(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
