package strategy

import (
	"math"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/flac"
	"github.com/EEG-DB/eegdb-codec/internal/codec/multichannel"
	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

const (
	minPredictiveSamples = 64
	minAdaptiveSamples   = 512
	minContainerSamples  = 1024
	estimateScaleSlots   = 32
)

// payloadEstimate describes an encoding family without running its encoder.
// Bytes is the estimated compressed payload only; storage headers are excluded.
type payloadEstimate struct {
	exact bool // No wrapper or calibration is needed for this size.
	algo  wire.Algo
	bytes int
	// baseBytes retains the uncalibrated estimate for observation feedback.
	baseBytes int
}

type estimateScales [estimateScaleSlots]uint16

func calibratePayloadEstimates(estimates []payloadEstimate, scales estimateScales) []payloadEstimate {
	calibrated := append([]payloadEstimate(nil), estimates...)
	for index := range calibrated {
		calibrated[index].baseBytes = calibrated[index].bytes
		slot := int(calibrated[index].algo)
		if calibrated[index].exact || slot < 0 || slot >= len(scales) || scales[slot] == 0 {
			continue
		}
		calibrated[index].bytes = scaledBytes(calibrated[index].bytes, int(scales[slot]))
	}
	return calibrated
}

func scaledBytes(bytes, permille int) int {
	if bytes <= 0 || permille <= 0 {
		return bytes
	}
	if bytes > math.MaxInt/permille {
		return math.MaxInt
	}
	return maxInt(1, (bytes*permille+500)/1000)
}

func estimateInt16Candidates(profile SignalProfile, sampleCount, segmentSamples int) []payloadEstimate {
	return estimatePCMCandidates(new(pcmCandidates), profile, sampleCount, segmentSamples, 2, false)
}

func estimateInt32Candidates(profile SignalProfile, sampleCount, segmentSamples int) []payloadEstimate {
	return estimatePCMCandidates(new(pcmCandidates), profile, sampleCount, segmentSamples, 3, true)
}

func estimateBundleCandidates(profile SignalProfile, channelCount, sampleCount, maxEncodedBytes int, sampleRate float64, allowFLAC bool) []payloadEstimate {
	return estimateBundleCandidatesWithSearch(profile, channelCount, sampleCount, maxEncodedBytes, sampleRate, allowFLAC, multichannel.StandardGraph)
}

func estimateBundleCandidatesWithSearch(profile SignalProfile, channelCount, sampleCount, maxEncodedBytes int, sampleRate float64, allowFLAC bool, search multichannel.GraphSearch) []payloadEstimate {
	if channelCount < 2 || sampleCount <= 0 || maxEncodedBytes <= 0 {
		return nil
	}
	estimates := []payloadEstimate{{algo: wire.AlgoNone, bytes: maxEncodedBytes}}
	descriptors := saturatingMultiply(channelCount, flac.BundleChannelDescSize)
	perChannel := estimateRiceStreamPayload(profile.bundleIndependentRiceBitsPermille, sampleCount)
	independent := saturatingMultiply(perChannel, channelCount)
	if allowFLAC && channelCount <= 8 {
		estimates = appendIfCompetitive(estimates, wire.AlgoMultiChannelFLAC, descriptors+128+independent*105/100, maxEncodedBytes, 1000)
	}
	referenceStreams := estimateRiceStreamsPayload(profile.bundleReferenceRiceBitsPermille, channelCount, sampleCount)
	estimates = appendIfCompetitive(estimates, wire.AlgoMultiChannelRice, descriptors+24+channelCount*12+referenceStreams, maxEncodedBytes, 1000)
	graphBytes := descriptors + estimateGraphRicePayload(profile.bundleGraphRiceBitsPermille, channelCount, sampleCount, search.FrameSamples(sampleRate))
	estimates = appendIfCompetitive(estimates, wire.AlgoGraphRice, graphBytes, maxEncodedBytes, 1000)
	return estimates
}

// Individual Rice shifts discard fractional remainders that the aggregate
// quotient retains. The bias approaches half a bit at larger k.
func correctedRiceBits(bits uint32) int {
	return int(bits) - min(440, max(0, (int(bits)-1500)/5))
}

func estimateRiceStreamPayload(bitsPermille uint32, sampleCount int) int {
	partitions := (sampleCount + 2047) / 2048
	overhead := 9 + partitions*5
	bits := saturatingMultiply(maxInt(0, sampleCount-partitions), correctedRiceBits(bitsPermille))
	if bits == math.MaxInt {
		return math.MaxInt
	}
	return overhead + (bits+7999)/8000
}

func estimateRiceStreamsPayload(bitsPermille uint32, streams, sampleCount int) int {
	return saturatingMultiply(estimateRiceStreamPayload(bitsPermille, sampleCount), streams)
}

func estimateGraphRicePayload(bitsPermille uint32, channelCount, sampleCount int, frameSamples int) int {
	frames := (sampleCount + frameSamples - 1) / frameSamples
	fixed := 20 + frames*8 + frames*(24+channelCount*30)
	residuals := saturatingMultiply(maxInt(0, sampleCount-frames), channelCount)
	bits := saturatingMultiply(residuals, correctedRiceBits(bitsPermille))
	if bits == math.MaxInt {
		return math.MaxInt
	}
	return fixed + (bits+7999)/8000
}

// Seven baseline candidates plus LPC. Append can still grow this slice.
type pcmCandidates [8]payloadEstimate

func estimatePCMCandidates(buf *pcmCandidates, profile SignalProfile, sampleCount, segmentSamples, sampleBytes int, int24 bool) []payloadEstimate {
	if sampleCount <= 0 {
		return nil
	}
	rawBytes := saturatingMultiply(sampleCount, sampleBytes)
	estimates := buf[:1]
	estimates[0] = payloadEstimate{algo: wire.AlgoNone, bytes: rawBytes}
	if sampleCount < 2 {
		return estimates
	}
	if segmentSamples < 2 {
		segmentSamples = segment.FallbackSamples
	}

	deltaBytes := estimateDeltaPayload(profile, sampleCount, segmentSamples, sampleBytes)
	estimates = appendIfCompetitive(estimates, wire.AlgoDeltaBitPack, deltaBytes, rawBytes, 1100)

	if sampleCount >= minPredictiveSamples {
		predictiveBytes := estimatePredictivePayload(profile, sampleCount, sampleBytes)
		estimates = appendIfCompetitive(estimates, wire.AlgoPredictiveRice, predictiveBytes, rawBytes, 1050)

		if int24 {
			frameBytes := 5 + packedBytes(sampleCount, int(profile.rangeBits))
			estimates = appendIfCompetitive(estimates, wire.AlgoFrameBitPack, frameBytes, rawBytes, 1050)
		}

		outlierSpread := maxInt(int(profile.deltaBits)-int(profile.deltaP90Bits), int(profile.secondBits)-int(profile.secondP90Bits))
		if sampleCount >= minAdaptiveSamples && outlierSpread >= 4 {
			adaptiveBytes := estimateAdaptivePayload(deltaBytes, predictiveBytes, sampleCount, segmentSamples)
			estimates = appendIfCompetitive(estimates, wire.AlgoAdaptivePCM, adaptiveBytes, rawBytes, 1050)
		}

		if sampleCount >= minContainerSamples && minInt(int(profile.deltaP90Bits), int(profile.secondP90Bits))+1 < sampleBytes*8-2 {
			flacBytes := 128 + predictiveBytes*95/100
			wavPackBytes := 192 + predictiveBytes*93/100
			estimates = appendIfCompetitive(estimates, wire.AlgoFLAC, flacBytes, rawBytes, 1000)
			estimates = appendIfCompetitive(estimates, wire.AlgoWavPack, wavPackBytes, rawBytes, 1000)
		}
	}
	return estimates
}

func estimateDeltaPayload(profile SignalProfile, sampleCount, segmentSamples, sampleBytes int) int {
	signalBytes := estimateDeltaSignalPayload(profile, sampleCount, segmentSamples, sampleBytes)

	// BlockCodecSmallest can compress a fixed-width stream far below its signal-layer
	// size when deltas repeat or evolve smoothly. Keep this correction separate
	// from the exact segmented layout so it can be calibrated independently.
	repeatDiscount := int(profile.deltaRepeatPermille) * 850 / 1000
	smoothDiscount := maxInt(0, 1000-int(profile.secondRatioPermille)) * 850 / 1000
	discountPermille := minInt(900, maxInt(repeatDiscount, smoothDiscount))
	wrappedBytes := block.HeaderSize + signalBytes*(1000-discountPermille)/1000
	return minInt(signalBytes, wrappedBytes)
}

func estimateDeltaSignalPayload(profile SignalProfile, sampleCount, segmentSamples, sampleBytes int) int {
	effectiveBits := int(profile.segmentDeltaMeanBits)
	effectiveBits += maxInt(0, int(profile.segmentDeltaP90Bits)-effectiveBits) / 4
	effectiveBits = minInt(effectiveBits, sampleBytes*8+1)
	if segmentSamples < 2 {
		segmentSamples = segment.FallbackSamples
	}
	// INT24 Delta stores the seed as an int32. Every segment starts
	// on a byte boundary, including a short final segment.
	header := 3
	if sampleBytes == 3 {
		header = 5
	}
	if sampleCount <= segmentSamples {
		return header + packedBytes(sampleCount-1, effectiveBits)
	}
	full, tail := sampleCount/segmentSamples, sampleCount%segmentSamples
	size := 8 + full*(4+header+packedBytes(segmentSamples-1, effectiveBits))
	if tail != 0 {
		size += 4 + header + packedBytes(tail-1, effectiveBits)
	}
	return size
}

func estimatePredictivePayload(profile SignalProfile, sampleCount, sampleBytes int) int {
	partitions := (sampleCount + 2047) / 2048
	overhead := 16 + partitions*12 + partitions*sampleBytes
	residuals := maxInt(0, sampleCount-partitions)
	bitsPermille := profile.riceBitsPermille
	if bitsPermille == 0 {
		// Synthetic/manual profiles do not necessarily carry sampled Rice cost.
		// A real all-zero residual still costs one Rice stop bit per sample.
		bitsPermille = uint32(minInt(int(profile.deltaP90Bits), int(profile.secondP90Bits))+2) * 1000
	}
	bits := saturatingMultiply(residuals, int(bitsPermille))
	if bits == math.MaxInt {
		return math.MaxInt
	}
	return overhead + (bits+7999)/8000
}

func estimateLPCPayload(profile SignalProfile, sampleCount, partitions int) int {
	if sampleCount <= 0 || partitions <= 0 {
		return 0
	}
	// The count comes from the encoder's proposed dynamic layout; smallest
	// may subsequently reduce it with exact-cost merging.
	// Order two is a prior, not an exact model: each coefficient and warm-up
	// sample costs six bytes on this wire format, regardless of PCM domain.
	const estimatedOrder = 2
	overhead := 16 + partitions*(12+estimatedOrder*6)
	residuals := maxInt(0, sampleCount-partitions*estimatedOrder)
	bitsPermille := profile.riceBitsPermille
	if bitsPermille == 0 {
		bitsPermille = uint32(minInt(int(profile.deltaP90Bits), int(profile.secondP90Bits))+2) * 1000
	}
	bits := saturatingMultiply(residuals, int(bitsPermille))
	if bits == math.MaxInt {
		return math.MaxInt
	}
	// Keep the conservative residual improvement prior separate from structural
	// costs so it never discounts headers, coefficients, or warm-up samples.
	return overhead + (scaledBytes(bits, 920)+7999)/8000
}

func estimateAdaptivePayload(deltaBytes, predictiveBytes, sampleCount, frameSamples int) int {
	if frameSamples < 256 {
		frameSamples = 256
	}
	if frameSamples > 2048 {
		frameSamples = 2048
	}
	frames := (sampleCount + frameSamples - 1) / frameSamples
	return 12 + frames*12 + minInt(deltaBytes, predictiveBytes)*94/100
}

func appendIfCompetitive(estimates []payloadEstimate, algo wire.Algo, bytes, rawBytes, maxPermille int) []payloadEstimate {
	limit := rawBytes
	if maxPermille > 1000 {
		extraPermille := maxPermille - 1000
		extra := rawBytes / 1000 * extraPermille
		if remainder := rawBytes % 1000; remainder > 0 {
			extra += remainder * extraPermille / 1000
		}
		if extra > math.MaxInt-rawBytes {
			limit = math.MaxInt
		} else {
			limit += extra
		}
	}
	if bytes > 0 && bytes <= limit {
		return append(estimates, payloadEstimate{algo: algo, bytes: bytes})
	}
	return estimates
}

func rankPayloadEstimates(estimates []payloadEstimate, policy SelectionMode, preferred wire.Algo) []payloadEstimate {
	ranked := append([]payloadEstimate(nil), estimates...)
	rankEstimatesInPlace(ranked, policy, preferred)
	return ranked
}

func rankEstimatesInPlace(ranked []payloadEstimate, policy SelectionMode, preferred wire.Algo) {
	rawBytes := math.MaxInt
	for _, estimate := range ranked {
		if estimate.algo == wire.AlgoNone {
			rawBytes = estimate.bytes
			break
		}
	}
	less := func(i, j int) bool {
		if policy == SelectionFast {
			leftUseful := ranked[i].algo != wire.AlgoNone && ranked[i].bytes*100 <= rawBytes*98
			rightUseful := ranked[j].algo != wire.AlgoNone && ranked[j].bytes*100 <= rawBytes*98
			if leftUseful != rightUseful {
				return leftUseful
			}
		}
		if policy == SelectionBalanced || policy == SelectionFast {
			leftCost, rightCost := estimateCandidateCost(ranked[i].algo, policy), estimateCandidateCost(ranked[j].algo, policy)
			if leftCost != rightCost {
				return leftCost < rightCost
			}
		}
		if ranked[i].bytes != ranked[j].bytes {
			return ranked[i].bytes < ranked[j].bytes
		}
		return estimateMatchesPreferred(ranked[i].algo, preferred) && !estimateMatchesPreferred(ranked[j].algo, preferred)
	}
	// A handful of candidates: stable insertion avoids reflective sorting
	// and lets the PCM planner keep the entire ranking on the stack.
	for i := 1; i < len(ranked); i++ {
		for j := i; j > 0 && less(j, j-1); j-- {
			ranked[j], ranked[j-1] = ranked[j-1], ranked[j]
		}
	}
	if policy == SelectionBalanced && len(ranked) > 1 {
		selected := ranked[0]
		for _, estimate := range ranked[1:] {
			from, to := estimateCandidateCost(selected.algo, policy), estimateCandidateCost(estimate.algo, policy)
			// Cap the fixed startup penalty for short PCM windows. A saving
			// above 5% justifies a Rice predictor even on a small payload.
			riceGain := (estimate.algo == wire.AlgoPredictiveRice || estimate.algo == wire.AlgoLPCRice) && estimate.bytes < selected.bytes-selected.bytes/20
			if worthwhileUpgrade(selected.bytes, estimate.bytes, from, to) || riceGain {
				selected = estimate
			}
		}
		for i := range ranked {
			if ranked[i].algo == selected.algo {
				ranked[0], ranked[i] = ranked[i], ranked[0]
				break
			}
		}
	}
}

func estimateCandidateCost(algo wire.Algo, mode SelectionMode) int {
	if algo == wire.AlgoDeltaBitPack {
		switch mode {
		case SelectionFast:
			return candidateCost(wire.AlgoLZ4)
		case SelectionBalanced:
			return candidateCost(wire.AlgoDeltaBitPack)
		default:
			return candidateCost(wire.AlgoZstd)
		}
	}
	return candidateCost(algo)
}

func filterEstimatesForMode(estimates []payloadEstimate, mode SelectionMode) []payloadEstimate {
	if mode != SelectionFast {
		return estimates
	}
	filtered := estimates[:0]
	for _, estimate := range estimates {
		switch estimate.algo {
		case wire.AlgoNone, wire.AlgoDeltaBitPack, wire.AlgoPredictiveRice, wire.AlgoFrameBitPack, wire.AlgoMultiChannelRice:
			filtered = append(filtered, estimate)
		}
	}
	return filtered
}

func estimateMatchesPreferred(estimated, preferred wire.Algo) bool {
	if estimated == preferred {
		return true
	}
	return estimated == wire.AlgoDeltaBitPack && (preferred == wire.AlgoLZ4 || preferred == wire.AlgoZstd)
}

func packedBytes(samples, bitsPerSample int) int {
	if samples <= 0 || bitsPerSample <= 0 {
		return 0
	}
	if uint64(samples) > math.MaxUint64/uint64(bitsPerSample) {
		return math.MaxInt
	}
	bits := uint64(samples) * uint64(bitsPerSample)
	bytes := bits / 8
	if bits%8 != 0 {
		bytes++
	}
	if bytes > uint64(math.MaxInt) {
		return math.MaxInt
	}
	return int(bytes)
}

func saturatingMultiply(a, b int) int {
	if a <= 0 || b <= 0 {
		return 0
	}
	if a > math.MaxInt/b {
		return math.MaxInt
	}
	return a * b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
