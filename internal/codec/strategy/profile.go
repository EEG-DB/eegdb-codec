package strategy

import "math/bits"

const (
	maxProfileTransitions = 2048
	maxProfileWindows     = 32
)

// signalProfile is a deterministic, bounded-cost summary of one candidate
// compression segment. The selector and payload estimators share this value so
// features are extracted once per segment.
type signalProfile struct {
	rangeBits, deltaBits, deltaP90Bits uint8
	secondBits, secondP90Bits          uint8
	segmentDeltaMeanBits               uint8
	segmentDeltaP90Bits                uint8
	zeroPermille, deltaRepeatPermille  uint16
	secondRatioPermille                uint16
	crossPermille                      uint16
	riceBitsPermille                   uint32
}

func profileValues[T ~int16 | ~int32](samples []T, segmentSamples int) signalProfile {
	if len(samples) < 2 {
		return signalProfile{}
	}
	if segmentSamples < 2 {
		segmentSamples = len(samples)
	}

	minValue, maxValue := int64(samples[0]), int64(samples[0])
	var maxDelta, maxSecond, zero, count, secondCount uint64
	var firstAbs, secondAbs uint64
	var deltaHistogram, secondHistogram [65]uint32
	var riceResidualSums [4]uint64
	var riceCount uint64
	var sampledSegmentIDs [maxProfileWindows]int
	var sampledSegmentBits [maxProfileWindows]uint8
	sampledSegments := 0
	for index := range sampledSegmentIDs {
		sampledSegmentIDs[index] = -1
	}

	visitWindow := func(first, end int) {
		previousValue := int64(samples[first-1])
		if previousValue < minValue {
			minValue = previousValue
		}
		if previousValue > maxValue {
			maxValue = previousValue
		}
		var previousDelta int64
		var previousPreviousValue, previousPreviousPreviousValue int64
		havePreviousDelta := false
		havePreviousPreviousValue := false
		havePreviousPreviousPreviousValue := false
		for i := first; i < end; i++ {
			value := int64(samples[i])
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
			if i%segmentSamples != 0 {
				segmentID := i / segmentSamples
				updateSampledSegmentWidth(sampledSegmentIDs[:], sampledSegmentBits[:], &sampledSegments, segmentID, signedBitWidth(width))
			}
			predictions := [4]int64{previousValue, previousValue, 0, previousValue}
			if havePreviousPreviousValue {
				predictions[1] = 2*previousValue - previousPreviousValue
				predictions[3] = predictions[1]
			}
			if havePreviousPreviousPreviousValue {
				predictions[3] = 3*previousValue - 3*previousPreviousValue + previousPreviousPreviousValue
			}
			for predictor, prediction := range predictions {
				riceResidualSums[predictor] += zigZag64(value - prediction)
			}
			riceCount++
			if havePreviousDelta {
				second := abs64(delta - previousDelta)
				if second > maxSecond {
					maxSecond = second
				}
				secondAbs += second
				secondHistogram[bits.Len64(second)]++
				secondCount++
			}
			previousPreviousPreviousValue, havePreviousPreviousPreviousValue = previousPreviousValue, havePreviousPreviousValue
			previousPreviousValue, havePreviousPreviousValue = previousValue, true
			previousValue, previousDelta, havePreviousDelta = value, delta, true
			count++
		}
	}

	totalTransitions := len(samples) - 1
	if totalTransitions <= maxProfileTransitions {
		visitWindow(1, len(samples))
	} else {
		transitionsPerWindow := maxProfileTransitions / maxProfileWindows
		lastStart := len(samples) - transitionsPerWindow
		for window := 0; window < maxProfileWindows; window++ {
			first := 1 + window*(lastStart-1)/(maxProfileWindows-1)
			visitWindow(first, first+transitionsPerWindow)
		}
	}
	segmentMeanBits, segmentP90Bits := summarizeSampledSegmentWidths(sampledSegmentBits[:sampledSegments])
	riceBitsPermille := bestRiceBitsPermille(riceResidualSums, riceCount)

	return signalProfile{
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

func signedBitWidth(unsigned uint8) uint8 {
	if unsigned == 0 {
		return 0
	}
	return unsigned + 1
}

func zigZag64(value int64) uint64 {
	return uint64(value<<1) ^ uint64(value>>63)
}

func bestRiceBitsPermille(residualSums [4]uint64, count uint64) uint32 {
	if count == 0 {
		return 0
	}
	best := ^uint64(0)
	for _, residualSum := range residualSums {
		for k := uint(0); k < 32; k++ {
			// sum(v)>>k differs from sum(v>>k) by less than count. That bounded
			// approximation removes 32 updates per predictor from every sampled
			// transition while retaining the Rice quotient/remainder cost shape.
			cost := count*(uint64(k)+1) + (residualSum >> k)
			if cost < best {
				best = cost
			}
		}
	}
	bitsPermille := best * 1000 / count
	if bitsPermille > uint64(^uint32(0)) {
		return ^uint32(0)
	}
	return uint32(bitsPermille)
}

func updateSampledSegmentWidth(ids []int, widths []uint8, count *int, id int, width uint8) {
	for index := 0; index < *count; index++ {
		if ids[index] == id {
			if width > widths[index] {
				widths[index] = width
			}
			return
		}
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

func profileBundle[T ~int16 | ~int32](channels [][]T) signalProfile {
	if len(channels) == 0 {
		return signalProfile{}
	}
	profile := profileValues(channels[0], len(channels[0]))
	limit := len(channels)
	if limit > 8 {
		limit = 8
	}
	var residual, baseline uint64
	for ch := 1; ch < limit; ch++ {
		if len(channels[ch]) != len(channels[ch-1]) || len(channels[ch]) < 2 {
			continue
		}
		step := (len(channels[ch]) - 1 + 256 - 1) / 256
		if step < 1 {
			step = 1
		}
		for i := step; i < len(channels[ch]); i += step {
			dx := int64(channels[ch-1][i]) - int64(channels[ch-1][i-step])
			dy := int64(channels[ch][i]) - int64(channels[ch][i-step])
			residual += abs64(dx - dy)
			baseline += abs64(dx) + abs64(dy)
		}
	}
	profile.crossPermille = uint16(min64(65535, 1000*residual/max64(baseline, 1)))
	return profile
}

func profileDrifted(a, b signalProfile) bool {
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
		absInt(int(a.crossPermille)-int(b.crossPermille)) > 180
}

func blendProfile(a, b signalProfile) signalProfile {
	return signalProfile{
		rangeBits:            blendUint8(a.rangeBits, b.rangeBits),
		deltaBits:            blendUint8(a.deltaBits, b.deltaBits),
		deltaP90Bits:         blendUint8(a.deltaP90Bits, b.deltaP90Bits),
		secondBits:           blendUint8(a.secondBits, b.secondBits),
		secondP90Bits:        blendUint8(a.secondP90Bits, b.secondP90Bits),
		segmentDeltaMeanBits: blendUint8(a.segmentDeltaMeanBits, b.segmentDeltaMeanBits),
		segmentDeltaP90Bits:  blendUint8(a.segmentDeltaP90Bits, b.segmentDeltaP90Bits),
		zeroPermille:         blendUint16(a.zeroPermille, b.zeroPermille),
		deltaRepeatPermille:  blendUint16(a.deltaRepeatPermille, b.deltaRepeatPermille),
		secondRatioPermille:  blendUint16(a.secondRatioPermille, b.secondRatioPermille),
		crossPermille:        blendUint16(a.crossPermille, b.crossPermille),
		riceBitsPermille:     blendUint32(a.riceBitsPermille, b.riceBitsPermille),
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
