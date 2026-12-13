package strategy

import (
	"github.com/eegdb/eegdb-codec/internal/codec/segment"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

const maxExactDeltaSamples = 16384

// Refine only admitted candidates. This keeps the cold comparison set stable
// and keeps the additional work off the cache-hit path.
func refineBalanced[T int16 | int32](samples []T, segmentSize, partitions int, p SignalProfile, estimates []payloadEstimate) {
	n := len(samples)
	for i, e := range estimates {
		switch e.algo {
		case wire.AlgoDeltaBitPack:
			if n <= maxExactDeltaSamples {
				size := deltabp.SegmentedSize(samples, segmentSize)
				estimates[i].exact = !balancedDeltaMayBenefit(p, size)
				// Smooth deltas need not repeat byte patterns. Preserve the
				// discount for repeated deltas or very low curvature.
				if estimates[i].exact || (p.deltaRepeatPermille < 250 && p.secondRatioPermille > 250) || !worthwhileUpgrade(size, e.bytes, candidateCost(wire.AlgoDeltaBitPack), candidateCost(wire.AlgoZstd)) {
					estimates[i].bytes = size
				}
			}
		case wire.AlgoPredictiveRice:
			// The aggregate quotient includes the fractional remainders discarded
			// by individual shifts. The bias tends to half a bit for larger k.
			parts := (n + 2047) / 2048
			bits := int(p.riceBitsPermille)
			correction := min(440, max(0, (bits-1500)/5))
			estimates[i].bytes = 9 + parts*5 + ((n-parts)*(bits-correction)+7999)/8000
		case wire.AlgoLPCRice:
			// Strong alternation or smooth motion can make the fixed Rice
			// predictors poor proxies for higher-order prediction.
			if p.secondRatioPermille < 1700 && p.secondRatioPermille > 750 {
				continue
			}
			if probe := lpcrice.EstimateBytes(samples, partitions); probe > 0 {
				estimates[i].bytes = min(e.bytes, probe)
			}
		}
	}
}

// pcmEstimates is shared by the production planner and standalone cost queries.
func pcmEstimates[T int16 | int32](x []T, segmentSize, width int, p SignalProfile, mode SelectionMode, scales estimateScales) []payloadEstimate {
	estimates := estimatePCMCandidates(p, len(x), segmentSize, width, width == 3)
	estimates = applyPCMPolicyEstimates(estimates, p, len(x), segmentSize, width, mode)
	if mode != SelectionFast && len(x) >= minPredictiveSamples {
		parts := lpcrice.PartitionCount(x)
		estimates = appendIfCompetitive(estimates, wire.AlgoLPCRice, estimateLPCPayload(p, len(x), parts), len(x)*width, 1050)
		if mode == SelectionBalanced {
			refineBalanced(x, segmentSize, parts, p, estimates)
		}
	}
	if scales == (estimateScales{}) {
		return filterEstimatesForMode(estimates, mode)
	}
	return filterEstimatesForMode(calibratePayloadEstimates(estimates, scales), mode)
}

// EstimateBalancedPCM returns the smallest predicted cold payload among
// admitted families, without allocating encoder plans or encoding the data.
func EstimateBalancedPCM[T int16 | int32](x []T, rate, seconds float64) (wire.Algo, int) {
	if len(x) == 0 {
		return wire.AlgoNone, 0
	}
	width := 2
	if _, ok := any(x).([]int32); ok {
		width = 3
	}
	size := segment.SamplesForRate(rate, seconds)
	p := profileValuesForMode(x, size, width, SelectionBalanced)
	estimates := pcmEstimates(x, size, width, p, SelectionBalanced, estimateScales{})
	best := estimates[0]
	for _, e := range estimates[1:] {
		if e.bytes < best.bytes {
			best = e
		}
	}
	return best.algo, best.bytes
}
