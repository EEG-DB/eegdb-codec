package strategy

import (
	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"math/bits"

	"github.com/EEG-DB/eegdb-codec/internal/codec/multichannel"
)

const (
	maxProfileTransitions      = 2048
	maxProfileWindows          = 32
	fastProfileTransitions     = 384
	balancedProfileTransitions = 768
	profileRefineGapPermille   = 60
)

// SignalProfile is a deterministic, bounded-cost summary of one candidate
// compression segment. The selector and payload estimators share this value so
// features are extracted once per segment.
type SignalProfile struct {
	// Measured reduction versus the original scalar winner. Only used to
	// preserve the bundle trial budget for this chunk, never averaged.
	archiveSavings                     int
	rangeBits, deltaBits, deltaP90Bits uint8
	secondBits, secondP90Bits          uint8
	segmentDeltaMeanBits               uint8
	segmentDeltaP90Bits                uint8
	zeroPermille, deltaRepeatPermille  uint16
	secondRatioPermille                uint16
	crossPermille                      uint16
	riceBitsPermille                   uint32
	bundleIndependentRiceBitsPermille  uint32
	bundleReferenceRiceBitsPermille    uint32
	bundleGraphRiceBitsPermille        uint32
}

func profileValues[T ~int16 | ~int32](samples []T, segmentSamples int) SignalProfile {
	return profileValuesWithBudget(samples, segmentSamples, maxProfileTransitions, 4)
}

func profileIndexedValues(sampleCount, segmentSamples int, valueAt func(int) int64) SignalProfile {
	return profileIndexedValuesWithBudget(sampleCount, segmentSamples, maxProfileTransitions, 4, valueAt)
}

func profileValuesForMode[T ~int16 | ~int32](samples []T, segmentSamples, sampleBytes int, mode SelectionMode) SignalProfile {
	switch mode {
	case SelectionFast:
		return profileValuesWithBudget(samples, segmentSamples, fastProfileTransitions, 2)
	case SelectionBalanced:
		profile := profileValuesWithBudget(samples, segmentSamples, balancedProfileTransitions, 4)
		if len(samples)-1 > balancedProfileTransitions && profileNeedsRefinement(profile, len(samples), segmentSamples, sampleBytes) {
			return profileValues(samples, segmentSamples)
		}
		return profile
	default:
		return profileValues(samples, segmentSamples)
	}
}

func profileValuesWithBudget[T ~int16 | ~int32](samples []T, segmentSamples, maxTransitions, ricePredictors int) SignalProfile {
	return profileIndexedValuesWithBudget(len(samples), segmentSamples, maxTransitions, ricePredictors, func(index int) int64 { return int64(samples[index]) })
}

func profileIndexedValuesWithBudget(sampleCount, segmentSamples, maxTransitions, ricePredictors int, valueAt func(int) int64) SignalProfile {
	if sampleCount < 2 {
		return SignalProfile{}
	}
	if segmentSamples < 2 {
		segmentSamples = segment.FallbackSamples
	}
	if ricePredictors < 1 {
		ricePredictors = 1
	} else if ricePredictors > 4 {
		ricePredictors = 4
	}

	minValue, maxValue := valueAt(0), valueAt(0)
	var maxDelta, maxSecond, zero, count, secondCount uint64
	var firstAbs, secondAbs uint64
	var deltaHistogram, secondHistogram [65]uint32
	var riceResidualSums [4]uint64
	var riceCount uint64
	var sampledSegmentIDs [maxProfileWindows]int
	var sampledSegmentBits [maxProfileWindows]uint8
	sampledSegments := 0

	visitWindow := func(first, end int) {
		previousValue := valueAt(first - 1)
		if previousValue < minValue {
			minValue = previousValue
		}
		if previousValue > maxValue {
			maxValue = previousValue
		}
		var previousDelta, previousSecond int64
		segmentID := first / segmentSamples
		segmentStart := segmentID * segmentSamples
		var segmentWidth uint8
		segmentVisited := false
		for i := first; i < end; i++ {
			value := valueAt(i)
			if value < minValue {
				minValue = value
			}
			if value > maxValue {
				maxValue = value
			}
			delta := value - previousValue
			absolute := abs64(delta)
			if absolute == 0 {
				zero++
			}
			if absolute > maxDelta {
				maxDelta = absolute
			}
			width := uint8(bits.Len64(absolute))
			firstAbs += absolute
			deltaHistogram[width]++
			// Segmented Delta starts each segment from an absolute value, so the
			// transition crossing a segment boundary is not part of its bit-pack.
			if i-segmentStart == segmentSamples {
				if segmentVisited {
					updateSampledSegmentWidth(sampledSegmentIDs[:], sampledSegmentBits[:], &sampledSegments, segmentID, segmentWidth)
				}
				segmentStart, segmentID = i, segmentID+1
				segmentWidth, segmentVisited = 0, false
			}
			folded := zigZag64(delta)
			if i != segmentStart {
				segmentWidth = max(segmentWidth, uint8(bits.Len64(folded)))
				segmentVisited = true
			}

			riceResidualSums[0] += folded
			secondDelta := delta
			if i > first {
				secondDelta -= previousDelta
				second := abs64(secondDelta)
				if second > maxSecond {
					maxSecond = second
				}
				secondAbs += second
				secondHistogram[bits.Len64(second)]++
				secondCount++
			}
			if ricePredictors >= 2 {
				riceResidualSums[1] += zigZag64(secondDelta)
			}
			if ricePredictors >= 3 {
				riceResidualSums[2] += zigZag64(value)
			}
			if ricePredictors == 4 {
				residual := secondDelta
				if i-first >= 2 {
					residual -= previousSecond
				}
				riceResidualSums[3] += zigZag64(residual)
			}
			riceCount++
			previousValue, previousDelta, previousSecond = value, delta, secondDelta
			count++
		}
		if segmentVisited {
			updateSampledSegmentWidth(sampledSegmentIDs[:], sampledSegmentBits[:], &sampledSegments, segmentID, segmentWidth)
		}
	}

	totalTransitions := sampleCount - 1
	if maxTransitions <= 0 || maxTransitions > maxProfileTransitions {
		maxTransitions = maxProfileTransitions
	}
	windows := minInt(maxProfileWindows, maxInt(1, maxTransitions/64))
	if totalTransitions <= maxTransitions {
		visitWindow(1, sampleCount)
	} else {
		transitionsPerWindow := maxTransitions / windows
		lastStart := sampleCount - transitionsPerWindow
		for window := 0; window < windows; window++ {
			first := 1
			if windows > 1 {
				first += window * (lastStart - 1) / (windows - 1)
			}
			visitWindow(first, first+transitionsPerWindow)
		}
	}
	segmentMeanBits, segmentP90Bits := summarizeSampledSegmentWidths(sampledSegmentBits[:sampledSegments])
	riceBitsPermille := bestRiceBitsPermille(riceResidualSums[:ricePredictors], riceCount)

	return SignalProfile{
		rangeBits:            uint8(bits.Len64(uint64(maxValue - minValue))),
		deltaBits:            uint8(bits.Len64(maxDelta)),
		deltaP90Bits:         histogramQuantileBits(deltaHistogram, count, 900),
		secondBits:           uint8(bits.Len64(maxSecond)),
		secondP90Bits:        histogramQuantileBits(secondHistogram, secondCount, 900),
		segmentDeltaMeanBits: segmentMeanBits,
		segmentDeltaP90Bits:  segmentP90Bits,
		zeroPermille:         uint16(1000 * zero / max64(count, 1)),
		deltaRepeatPermille:  uint16(1000 * secondHistogram[0] / uint32(max64(secondCount, 1))),
		secondRatioPermille:  uint16(min64(65535, 1000*secondAbs/max64(firstAbs, 1))),
		riceBitsPermille:     riceBitsPermille,
	}
}

func zigZag64(value int64) uint64 {
	return uint64(value<<1) ^ uint64(value>>63)
}

func bestRiceBitsPermille(residualSums []uint64, count uint64) uint32 {
	if count == 0 {
		return 0
	}
	best := ^uint64(0)
	for _, residualSum := range residualSums {
		// The cost difference for k -> k+1 is count minus half
		// the current quotient sum. Once nonnegative it stays so.
		for k := uint(0); k < 32; k++ {
			// sum(v)>>k differs from sum(v>>k) by less than count. That bounded
			// approximation removes 32 updates per predictor from every sampled
			// transition while retaining the Rice quotient/remainder cost shape.
			cost := count*(uint64(k)+1) + (residualSum >> k)
			if cost < best {
				best = cost
			}
			if residualSum>>k <= 2*count {
				break
			}
		}
	}
	bitsPermille := best * 1000 / count
	if bitsPermille > uint64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(bitsPermille)
}

func profileNeedsRefinement(profile SignalProfile, sampleCount, segmentSamples, sampleBytes int) bool {
	estimates := estimatePCMCandidates(new(pcmCandidates), profile, sampleCount, segmentSamples, sampleBytes, sampleBytes == 3)
	best, runnerUp := int(^uint(0)>>1), int(^uint(0)>>1)
	for _, estimate := range estimates {
		if estimate.bytes < best {
			best, runnerUp = estimate.bytes, best
		} else if estimate.bytes < runnerUp {
			runnerUp = estimate.bytes
		}
	}
	return best > 0 && runnerUp < int(^uint(0)>>1) && int64(runnerUp-best)*1000 <= int64(best)*profileRefineGapPermille
}

func updateSampledSegmentWidth(ids []int, widths []uint8, count *int, id int, width uint8) {
	// Sample windows visit segment IDs in increasing order.
	if last := *count - 1; last >= 0 && ids[last] == id {
		widths[last] = max(widths[last], width)
		return
	}
	if *count < len(ids) {
		ids[*count], widths[*count] = id, width
		(*count)++
	}
}

func summarizeSampledSegmentWidths(widths []uint8) (uint8, uint8) {
	if len(widths) == 0 {
		return 0, 0
	}
	var histogram [65]uint32
	var sum uint64
	for _, width := range widths {
		histogram[width]++
		sum += uint64(width)
	}
	mean := uint8((sum + uint64(len(widths))/2) / uint64(len(widths)))
	return mean, histogramQuantileBits(histogram, uint64(len(widths)), 900)
}

func histogramQuantileBits(histogram [65]uint32, count uint64, permille uint64) uint8 {
	if count == 0 {
		return 0
	}
	target := (count*permille + 999) / 1000
	var cumulative uint64
	for width, frequency := range histogram {
		cumulative += uint64(frequency)
		if cumulative >= target {
			return uint8(width)
		}
	}
	return 64
}

func profileBundle[T ~int16 | ~int32](channels [][]T) SignalProfile {
	return profileBundleWithSearch(channels, multichannel.StandardGraph)
}

func profileBundleWithSearch[T ~int16 | ~int32](channels [][]T, search multichannel.GraphSearch) SignalProfile {
	if len(channels) == 0 {
		return SignalProfile{}
	}
	sampleCount := len(channels[0])
	profiles := make([]SignalProfile, len(channels))
	for channel := range channels {
		if len(channels[channel]) != sampleCount {
			return SignalProfile{}
		}
		profiles[channel] = profileValues(channels[channel], sampleCount)
	}
	return profileBundleFromProfilesWithSearch(channels, profiles, search)
}

func profileBundleFromProfiles[T ~int16 | ~int32](channels [][]T, profiles []SignalProfile) SignalProfile {
	return profileBundleFromProfilesWithSearch(channels, profiles, multichannel.StandardGraph)
}

func profileBundleFromProfilesWithSearch[T ~int16 | ~int32](channels [][]T, profiles []SignalProfile, search multichannel.GraphSearch) SignalProfile {
	if len(channels) == 0 || len(profiles) != len(channels) {
		return SignalProfile{}
	}
	sampleCount := len(channels[0])
	var independentBits uint64
	for channel := range channels {
		if len(channels[channel]) != sampleCount {
			return SignalProfile{}
		}
		independentBits += uint64(profiles[channel].riceBitsPermille)
	}
	profile := averageProfiles(profiles)
	referenceBits := uint64(profiles[0].riceBitsPermille)
	graphBits := referenceBits
	for channel := 1; channel < len(channels); channel++ {
		unit, fitted := channelRiceCostsWithSearch(channels[channel], channels[0], search)
		referenceBits += uint64(unit)
		bestBits := min(profiles[channel].riceBitsPermille, fitted)
		parents := multichannel.GraphParents(channels, channel, search)
		for _, parent := range parents {
			if parent < 0 {
				continue
			}
			_, candidate := channelRiceCostsWithSearch(channels[channel], channels[parent], search)
			bestBits = min(bestBits, candidate)
		}
		if search == multichannel.ArchiveGraph {
			if pair, ok := multichannel.ProbeGraphPair(channels, channel, parents); ok {
				bestBits = min(bestBits, pairRiceCost(channels, channel, pair))
			}
		}
		graphBits += uint64(bestBits)
	}
	channelCount := uint64(len(channels))
	profile.bundleIndependentRiceBitsPermille = uint32(independentBits / channelCount)
	profile.bundleReferenceRiceBitsPermille = uint32(referenceBits / channelCount)
	profile.bundleGraphRiceBitsPermille = uint32(graphBits / channelCount)
	profile.crossPermille = uint16(min64(65535, 1000*graphBits/max64(independentBits, 1)))
	return profile
}

// Use the same disjoint runs and gap resets as the single-parent estimate.
func pairRiceCost[T ~int16 | ~int32](channels [][]T, channel int, pair multichannel.GraphPair) uint32 {
	const width = 64
	n := len(channels[channel])
	runs := min(6, 1+(n-1)/width)
	size := min(n/runs, width)
	var residual, zero [width]int32
	var sums [4]uint64
	for run := range runs {
		start := run * (n - size) / max(1, runs-1)
		for i, v := range channels[channel][start : start+size] {
			residual[i] = int32(v) - pair.Predict(int32(channels[pair.A][start+i]), int32(channels[pair.B][start+i]))
		}
		accumulateRice(&sums, residual[:size], zero[:size], multichannel.GraphCoeffOne)
	}
	return bestRiceBitsPermille(sums[:], uint64(runs*(size-1)))
}

// channelRiceCosts samples up to six contiguous runs across the window.
// MC Rice always subtracts its parent directly. Graph Rice may fit a Q12
// coefficient instead. Reset predictor history at every gap.
func channelRiceCosts[T ~int16 | ~int32](values, parent []T) (unit, graph uint32) {
	return channelRiceCostsWithSearch(values, parent, multichannel.StandardGraph)
}

func channelRiceCostsWithSearch[T ~int16 | ~int32](values, parent []T, search multichannel.GraphSearch) (unit, graph uint32) {
	n := len(values)
	if n < 2 || n != len(parent) {
		return 0, 0
	}
	const width = 64
	runs := min(6, 1+(n-1)/width)
	size := min(n/runs, width)
	var direct, scaled, differential [4]uint64
	hasAlternate := false
	for run := 0; run < runs; run++ {
		start := run * (n - size) / max(1, runs-1)
		x, y := parent[start:start+size], values[start:start+size]
		coeff, alternate := multichannel.GraphFits(y, x, search)
		before := direct
		accumulateRice(&direct, y, x, multichannel.GraphCoeffOne)
		if coeff == multichannel.GraphCoeffOne {
			for i := range scaled {
				scaled[i] += direct[i] - before[i]
			}
		} else {
			accumulateRice(&scaled, y, x, coeff)
		}
		if alternate != 0 {
			if !hasAlternate {
				differential = before
				hasAlternate = true
			}
			accumulateRice(&differential, y, x, alternate)
		} else if hasAlternate {
			for i := range differential {
				differential[i] += direct[i] - before[i]
			}
		}
	}
	count := uint64(runs * (size - 1))
	unit = bestRiceBitsPermille(direct[:], count)
	graph = min(unit, bestRiceBitsPermille(scaled[:], count))
	if hasAlternate {
		graph = min(graph, bestRiceBitsPermille(differential[:], count))
	}
	return unit, graph
}

func accumulateRice[T ~int16 | ~int32](sums *[4]uint64, values, parent []T, coeff int32) {
	var prev, d1, d2 int64
	for i, v := range values {
		ref := int32(parent[i])
		if coeff != multichannel.GraphCoeffOne {
			ref = multichannel.GraphScaleSample(ref, coeff)
		}
		r := int64(v) - int64(ref)
		if i > 0 {
			d := r - prev
			second := d - d1
			sums[0] += zigZag64(d)
			sums[1] += zigZag64(second)
			sums[2] += zigZag64(r)
			sums[3] += zigZag64(second - d2)
			d1, d2 = d, second
		}
		prev = r
	}
}

func averageProfiles(profiles []SignalProfile) SignalProfile {
	if len(profiles) == 0 {
		return SignalProfile{}
	}
	var rangeBits, deltaBits, deltaP90Bits, secondBits, secondP90Bits uint64
	var segmentMean, segmentP90, zero, repeat, secondRatio, riceBits uint64
	for _, profile := range profiles {
		rangeBits += uint64(profile.rangeBits)
		deltaBits += uint64(profile.deltaBits)
		deltaP90Bits += uint64(profile.deltaP90Bits)
		secondBits += uint64(profile.secondBits)
		secondP90Bits += uint64(profile.secondP90Bits)
		segmentMean += uint64(profile.segmentDeltaMeanBits)
		segmentP90 += uint64(profile.segmentDeltaP90Bits)
		zero += uint64(profile.zeroPermille)
		repeat += uint64(profile.deltaRepeatPermille)
		secondRatio += uint64(profile.secondRatioPermille)
		riceBits += uint64(profile.riceBitsPermille)
	}
	count := uint64(len(profiles))
	return SignalProfile{
		rangeBits:            uint8(rangeBits / count),
		deltaBits:            uint8(deltaBits / count),
		deltaP90Bits:         uint8(deltaP90Bits / count),
		secondBits:           uint8(secondBits / count),
		secondP90Bits:        uint8(secondP90Bits / count),
		segmentDeltaMeanBits: uint8(segmentMean / count),
		segmentDeltaP90Bits:  uint8(segmentP90 / count),
		zeroPermille:         uint16(zero / count),
		deltaRepeatPermille:  uint16(repeat / count),
		secondRatioPermille:  uint16(secondRatio / count),
		riceBitsPermille:     uint32(riceBits / count),
	}
}

func profileDrifted(a, b SignalProfile) bool {
	return absInt(int(a.rangeBits)-int(b.rangeBits)) > 2 ||
		absInt(int(a.deltaBits)-int(b.deltaBits)) > 2 ||
		absInt(int(a.deltaP90Bits)-int(b.deltaP90Bits)) > 2 ||
		absInt(int(a.secondP90Bits)-int(b.secondP90Bits)) > 2 ||
		absInt(int(a.segmentDeltaMeanBits)-int(b.segmentDeltaMeanBits)) > 2 ||
		absInt(int(a.segmentDeltaP90Bits)-int(b.segmentDeltaP90Bits)) > 2 ||
		absInt(int(a.zeroPermille)-int(b.zeroPermille)) > 180 ||
		absInt(int(a.deltaRepeatPermille)-int(b.deltaRepeatPermille)) > 180 ||
		absInt(int(a.secondRatioPermille)-int(b.secondRatioPermille)) > 300 ||
		absInt(int(a.riceBitsPermille)-int(b.riceBitsPermille)) > 2000 ||
		absInt(int(a.bundleIndependentRiceBitsPermille)-int(b.bundleIndependentRiceBitsPermille)) > 2000 ||
		absInt(int(a.bundleReferenceRiceBitsPermille)-int(b.bundleReferenceRiceBitsPermille)) > 2000 ||
		absInt(int(a.bundleGraphRiceBitsPermille)-int(b.bundleGraphRiceBitsPermille)) > 2000 ||
		absInt(int(a.crossPermille)-int(b.crossPermille)) > 180
}

func blendProfile(a, b SignalProfile) SignalProfile {
	return SignalProfile{
		rangeBits:                         blendUint8(a.rangeBits, b.rangeBits),
		deltaBits:                         blendUint8(a.deltaBits, b.deltaBits),
		deltaP90Bits:                      blendUint8(a.deltaP90Bits, b.deltaP90Bits),
		secondBits:                        blendUint8(a.secondBits, b.secondBits),
		secondP90Bits:                     blendUint8(a.secondP90Bits, b.secondP90Bits),
		segmentDeltaMeanBits:              blendUint8(a.segmentDeltaMeanBits, b.segmentDeltaMeanBits),
		segmentDeltaP90Bits:               blendUint8(a.segmentDeltaP90Bits, b.segmentDeltaP90Bits),
		zeroPermille:                      blendUint16(a.zeroPermille, b.zeroPermille),
		deltaRepeatPermille:               blendUint16(a.deltaRepeatPermille, b.deltaRepeatPermille),
		secondRatioPermille:               blendUint16(a.secondRatioPermille, b.secondRatioPermille),
		crossPermille:                     blendUint16(a.crossPermille, b.crossPermille),
		riceBitsPermille:                  blendUint32(a.riceBitsPermille, b.riceBitsPermille),
		bundleIndependentRiceBitsPermille: blendUint32(a.bundleIndependentRiceBitsPermille, b.bundleIndependentRiceBitsPermille),
		bundleReferenceRiceBitsPermille:   blendUint32(a.bundleReferenceRiceBitsPermille, b.bundleReferenceRiceBitsPermille),
		bundleGraphRiceBitsPermille:       blendUint32(a.bundleGraphRiceBitsPermille, b.bundleGraphRiceBitsPermille),
	}
}

func blendUint8(a, b uint8) uint8    { return uint8((uint16(a)*3 + uint16(b)) / 4) }
func blendUint16(a, b uint16) uint16 { return uint16((uint32(a)*3 + uint32(b)) / 4) }
func blendUint32(a, b uint32) uint32 { return uint32((uint64(a)*3 + uint64(b)) / 4) }

func abs64(v int64) uint64 {
	if v < 0 {
		return uint64(-v)
	}
	return uint64(v)
}

func min64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

func max64(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
