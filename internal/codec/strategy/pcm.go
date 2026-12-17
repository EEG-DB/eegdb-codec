package strategy

import (
	"fmt"
	"sort"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/flac"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/wavpack"
	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/adaptivepcm"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/columnar"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/framebp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rans"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/raw"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/sharedhuffman"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// pcmCandidate 是一次编码尝试的结果。
type pcmCandidate struct {
	payload  []byte
	algo     wire.Algo
	prepared *lpcrice.Prepared
}

func (candidate pcmCandidate) size() int {
	if candidate.prepared != nil {
		return candidate.prepared.EncodedSize()
	}
	return len(candidate.payload)
}

type adaptivePCMResult struct {
	payload          []byte
	algo             wire.Algo
	plannedAlgo      wire.Algo
	winnerBytes      int
	winnerEstimate   int // Uncalibrated estimate used to update the correction scale.
	decisionEstimate int // Calibrated estimate that won the current ranking.
	runnerUpBytes    int
	encodingPlan     EncodingPlan
}

// EncodingPlan retains codec-specific analysis that can be reused while a
// stream's signal profile remains stable.
type EncodingPlan struct {
	lpc *lpcrice.Plan
}

func encodeInt16Adaptive(samples []int16, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	result, err := encodeInt16AdaptiveDetailed(samples, sampleRate, segmentDurationSec)
	return result.payload, result.algo, err
}

func encodeInt16AdaptiveDetailed(samples []int16, sampleRate, segmentDurationSec float64) (adaptivePCMResult, error) {
	return encodeInt16AdaptiveEstimated(samples, sampleRate, segmentDurationSec, profileValues(samples, segment.SamplesForRate(sampleRate, segmentDurationSec)), SelectionSmallest, wire.AlgoNone, estimateScales{})
}

func encodeInt32Adaptive(samples []int32, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	result, err := encodeInt32AdaptiveDetailed(samples, sampleRate, segmentDurationSec)
	return result.payload, result.algo, err
}

func encodeInt32AdaptiveDetailed(samples []int32, sampleRate, segmentDurationSec float64) (adaptivePCMResult, error) {
	return encodeInt32AdaptiveEstimated(samples, sampleRate, segmentDurationSec, profileValues(samples, segment.SamplesForRate(sampleRate, segmentDurationSec)), SelectionSmallest, wire.AlgoNone, estimateScales{})
}

type estimatedPCMPlan struct {
	payloadEstimate
	// The signal lacks evidence of repeated or smoothly evolving deltas.
	// Keep Delta in normal size order instead of forcing a wrapper trial.
	weakWrap   bool
	encode     func() ([]byte, wire.Algo, error)
	prepareLPC func() (*lpcrice.Prepared, error)
}

type encodedPCMPlan struct {
	candidate    pcmCandidate
	planned      wire.Algo
	estimate     int
	baseEstimate int
}

func encodeInt16AdaptiveEstimated(samples []int16, sampleRate, segmentDurationSec float64, profile SignalProfile, policy SelectionMode, preferred wire.Algo, scales estimateScales) (adaptivePCMResult, error) {
	plans := int16Plans(samples, sampleRate, segmentDurationSec, profile, policy, scales)
	result, err := encodeEstimatedPCMPlans(plans, policy, preferred)
	if err == nil && policy != SelectionFast {
		result = considerDiscrete(samples, result)
	}
	return result, err
}

func int16Plans(samples []int16, sampleRate, segmentDurationSec float64, profile SignalProfile, policy SelectionMode, scales estimateScales) []estimatedPCMPlan {
	segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
	var prepared deltabp.Plan[int16]
	estimates := pcmEstimates(new(pcmCandidates), samples, segmentSize, 2, profile, policy, scales, &prepared)
	plans := make([]estimatedPCMPlan, 0, len(estimates))
	for _, estimate := range estimates {
		plan := estimatedPCMPlan{payloadEstimate: estimate}
		switch estimate.algo {
		case wire.AlgoNone:
			plan.encode = func() ([]byte, wire.Algo, error) { return raw.EncodeInt16(samples), wire.AlgoNone, nil }
		case wire.AlgoDeltaBitPack:
			plan.weakWrap = policy == SelectionSmallest && !compressibleDelta(profile)
			plan.encode = deltaEncoder(prepared, samples, segmentSize, policy, profile, deltabp.EncodeSegmentedInt16)
		case wire.AlgoPredictiveRice:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := rice.EncodePredictiveRiceInt16(samples)
				return payload, wire.AlgoPredictiveRice, err
			}
		case wire.AlgoLPCRice:
			plan.prepareLPC = func() (*lpcrice.Prepared, error) {
				if policy == SelectionSmallest {
					return lpcrice.PrepareInt16Smallest(samples)
				}
				return lpcrice.PrepareInt16(samples)
			}
		case wire.AlgoFLAC:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := flac.EncodeInt16(samples, sampleRate)
				return payload, wire.AlgoFLAC, err
			}
		case wire.AlgoWavPack:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := wavpack.EncodeInt16(samples, sampleRate)
				return payload, wire.AlgoWavPack, err
			}
		case wire.AlgoAdaptivePCM:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := adaptivepcm.EncodeInt16(samples, segmentSize)
				return payload, wire.AlgoAdaptivePCM, err
			}
		}
		if plan.encode != nil || plan.prepareLPC != nil {
			plans = append(plans, plan)
		}
	}

	return plans
}

func encodeInt32AdaptiveEstimated(samples []int32, sampleRate, segmentDurationSec float64, profile SignalProfile, policy SelectionMode, preferred wire.Algo, scales estimateScales) (adaptivePCMResult, error) {
	plans := int32Plans(samples, sampleRate, segmentDurationSec, profile, policy, scales)
	result, err := encodeEstimatedPCMPlans(plans, policy, preferred)
	if err == nil && policy != SelectionFast {
		result = considerDiscrete(samples, result)
	}
	return result, err
}

func int32Plans(samples []int32, sampleRate, segmentDurationSec float64, profile SignalProfile, policy SelectionMode, scales estimateScales) []estimatedPCMPlan {
	segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
	var prepared deltabp.Plan[int32]
	estimates := pcmEstimates(new(pcmCandidates), samples, segmentSize, 3, profile, policy, scales, &prepared)
	plans := make([]estimatedPCMPlan, 0, len(estimates))
	for _, estimate := range estimates {
		plan := estimatedPCMPlan{payloadEstimate: estimate}
		switch estimate.algo {
		case wire.AlgoNone:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := raw.EncodeInt24(samples)
				return payload, wire.AlgoNone, err
			}
		case wire.AlgoDeltaBitPack:
			plan.weakWrap = policy == SelectionSmallest && !compressibleDelta(profile)
			plan.encode = deltaEncoder(prepared, samples, segmentSize, policy, profile, deltabp.EncodeSegmentedInt32)
		case wire.AlgoPredictiveRice:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := rice.EncodePredictiveRiceInt32(samples)
				return payload, wire.AlgoPredictiveRice, err
			}
		case wire.AlgoLPCRice:
			plan.prepareLPC = func() (*lpcrice.Prepared, error) {
				if policy == SelectionSmallest {
					return lpcrice.PrepareInt32Smallest(samples)
				}
				return lpcrice.PrepareInt32(samples)
			}
		case wire.AlgoFLAC:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := flac.EncodeInt24(samples, sampleRate)
				return payload, wire.AlgoFLAC, err
			}
		case wire.AlgoWavPack:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := wavpack.EncodeInt24(samples, sampleRate)
				return payload, wire.AlgoWavPack, err
			}
		case wire.AlgoAdaptivePCM:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := adaptivepcm.EncodeInt32(samples, segmentSize)
				return payload, wire.AlgoAdaptivePCM, err
			}
		case wire.AlgoFrameBitPack:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := framebp.FrameBitPackCompressInt32(samples)
				return payload, wire.AlgoFrameBitPack, err
			}
		}
		if plan.encode != nil || plan.prepareLPC != nil {
			plans = append(plans, plan)
		}
	}

	return plans
}

func deltaEncoder[T int16 | int32](plan deltabp.Plan[T], samples []T, segmentSize int, mode SelectionMode, profile SignalProfile, encode func([]T, int) ([]byte, error)) func() ([]byte, wire.Algo, error) {
	return func() ([]byte, wire.Algo, error) {
		var payload []byte
		var err error
		if plan.Size() > 0 {
			payload, err = plan.Encode()
		} else {
			payload, err = encode(samples, segmentSize)
		}
		if err != nil {
			return nil, 0, err
		}
		return wrapAdaptiveDelta(payload, mode, profile)
	}
}

func compressibleDelta(profile SignalProfile) bool {
	return profile.deltaBits != 0 &&
		(profile.deltaRepeatPermille >= 250 || profile.secondRatioPermille <= 750)
}

// A Zstd trial needs a compressible residual and enough packed bytes to pay
// its startup cost. This lets low-rate streams qualify at short time windows.
func balancedDeltaMayBenefit(profile SignalProfile, deltaBytes int) bool {
	return compressibleDelta(profile) &&
		worthwhileUpgrade(deltaBytes, block.HeaderSize+1, candidateCost(wire.AlgoDeltaBitPack), candidateCost(wire.AlgoZstd))
}

func wrapAdaptiveDelta(delta []byte, policy SelectionMode, profile SignalProfile) ([]byte, wire.Algo, error) {
	if policy != SelectionBalanced {
		return block.Wrap(delta, wire.AlgoDeltaBitPack, adaptiveBlockCodec(policy))
	}
	if !balancedDeltaMayBenefit(profile, len(delta)) {
		return delta, wire.AlgoDeltaBitPack, nil
	}
	payload, algo, err := block.Wrap(delta, wire.AlgoDeltaBitPack, block.BlockCodecZstd)
	if err != nil || worthwhileUpgrade(len(delta), len(payload), candidateCost(wire.AlgoDeltaBitPack), candidateCost(algo)) {
		return payload, algo, err
	}
	return delta, wire.AlgoDeltaBitPack, nil
}

func applyPCMPolicyEstimates(estimates []payloadEstimate, profile SignalProfile, sampleCount, segmentSamples, sampleBytes int, policy SelectionMode) []payloadEstimate {
	if policy != SelectionBalanced {
		return estimates
	}
	deltaBytes := estimateDeltaSignalPayload(profile, sampleCount, segmentSamples, sampleBytes)
	if !balancedDeltaMayBenefit(profile, deltaBytes) {
		for index := range estimates {
			if estimates[index].algo == wire.AlgoDeltaBitPack {
				estimates[index].bytes = deltaBytes
				break
			}
		}
	}
	return estimates
}

func encodeEstimatedPCMPlans(plans []estimatedPCMPlan, policy SelectionMode, preferred wire.Algo) (adaptivePCMResult, error) {
	if len(plans) == 0 {
		return adaptivePCMResult{}, fmt.Errorf("no compression candidate available")
	}
	var local pcmCandidates
	estimates := local[:0]
	// wire.Algo is a byte. This table stores an index, not a copy of each
	// plan and its closures. Raw and Delta are also accessed out of order.
	var indexByAlgo [256]uint8
	var rawPlan, deltaPlan *estimatedPCMPlan
	for i, plan := range plans {
		estimates = append(estimates, plan.payloadEstimate)
		indexByAlgo[plan.algo] = uint8(i)
		switch plan.algo {
		case wire.AlgoNone:
			rawPlan = &plans[i]
		case wire.AlgoDeltaBitPack:
			deltaPlan = &plans[i]
		}
	}
	ranked := estimates
	rankEstimatesInPlace(ranked, policy, preferred)
	// Divert a wrapper trial only to the lightweight fixed Rice predictor.
	// Unconditionally promoting a container encoder is expensive on noise.
	preferRice := len(ranked) > 1 && ranked[1].algo == wire.AlgoPredictiveRice &&
		preferred != wire.AlgoLZ4 && preferred != wire.AlgoZstd
	validateDelta := deltaPlan != nil && policy != SelectionFast && !deltaPlan.exact &&
		!(deltaPlan.weakWrap && preferRice)
	if validateDelta && len(ranked) > 1 && ranked[0].algo == wire.AlgoLPCRice {
		// Delta+adaptive may become dramatically smaller after its fixed-width
		// stream is compressed. Keep Delta in the challenger slot when LPC leads.
		for index := 1; index < len(ranked); index++ {
			if ranked[index].algo == wire.AlgoDeltaBitPack {
				ranked[1], ranked[index] = ranked[index], ranked[1]
				break
			}
		}
	}
	var firstErr error
	encoded := make([]encodedPCMPlan, 0, 2)
	rawBytes := 0
	if rawPlan != nil {
		rawBytes = rawPlan.bytes
	}
	primaryRank := -1
	for index, estimate := range ranked {
		plan := plans[indexByAlgo[estimate.algo]]
		var candidate pcmCandidate
		var err error
		if plan.prepareLPC != nil {
			candidate.algo = wire.AlgoLPCRice
			candidate.prepared, err = plan.prepareLPC()
		} else {
			candidate.payload, candidate.algo, err = plan.encode()
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}

		baseEstimate := estimate.baseBytes
		if baseEstimate == 0 {
			baseEstimate = estimate.bytes
		}
		encoded = append(encoded, encodedPCMPlan{candidate: candidate, planned: estimate.algo, estimate: estimate.bytes, baseEstimate: baseEstimate})
		if primaryRank < 0 {
			primaryRank = index
			if policy == SelectionFast {
				break
			}
			forceDeltaValidation := validateDelta && estimate.algo == wire.AlgoLPCRice && index+1 < len(ranked) && ranked[index+1].algo == wire.AlgoDeltaBitPack
			if !forceDeltaValidation && policy == SelectionBalanced && index+1 < len(ranked) {
				// The second cost-ranked entry may be raw or Delta even
				// when a cheaper predicted payload is available after a miss.
				if candidate.size() > estimate.bytes+estimate.bytes/10 {
					for i := index + 2; i < len(ranked); i++ {
						if ranked[i].bytes < ranked[index+1].bytes {
							ranked[index+1], ranked[i] = ranked[i], ranked[index+1]
						}
					}
				}
				next := ranked[index+1]
				// A raw fallback is already checked against the measured winner below.
				// Do not materialize an unlikely challenger on every LPC selection.
				if next.algo == wire.AlgoNone || next.bytes > candidate.size()+candidate.size()*3/100 {
					break
				}
			}
			// A material underestimate can reorder the candidates even if
			// the error is under the general 25% validation threshold.
			overtaken := index+1 < len(ranked) && ranked[index+1].bytes < candidate.size() &&
				candidateCost(ranked[index+1].algo) <= candidateCost(wire.AlgoLPCRice)
			if !forceDeltaValidation && !overtaken && !shouldValidatePCMChallenger(ranked, index, candidate.size(), rawBytes) {
				break
			}
			continue
		}
		break
	}
	if len(encoded) > 0 {
		winnerIndex := chooseEncodedPCMPlan(encoded, policy)
		winner := encoded[winnerIndex]
		runnerUpBytes := winner.estimate
		if len(encoded) > 1 {
			runnerUpBytes = encoded[1-winnerIndex].candidate.size()
		} else if primaryRank+1 < len(ranked) {
			runnerUpBytes = ranked[primaryRank+1].bytes
		}
		if winner.planned != wire.AlgoNone {
			if rawPlan != nil && winner.candidate.size() >= rawPlan.bytes {
				rawPayload, rawAlgo, rawErr := rawPlan.encode()
				if rawErr == nil {
					return adaptivePCMResult{payload: rawPayload, algo: rawAlgo, plannedAlgo: wire.AlgoNone, winnerBytes: len(rawPayload), winnerEstimate: rawPlan.bytes, decisionEstimate: rawPlan.bytes, runnerUpBytes: winner.candidate.size()}, nil
				}
			}
		}
		var encodingPlan EncodingPlan
		if winner.candidate.prepared != nil {
			winner.candidate.payload = winner.candidate.prepared.Encode()
			encodingPlan.lpc = winner.candidate.prepared.Plan()
		}
		return adaptivePCMResult{payload: winner.candidate.payload, algo: winner.candidate.algo, plannedAlgo: winner.planned, winnerBytes: winner.candidate.size(), winnerEstimate: winner.baseEstimate, decisionEstimate: winner.estimate, runnerUpBytes: runnerUpBytes, encodingPlan: encodingPlan}, nil
	}
	if firstErr != nil {
		return adaptivePCMResult{}, firstErr
	}
	return adaptivePCMResult{}, fmt.Errorf("no compression candidate produced a payload")
}

const (
	challengerEstimateGapPermille = 100
	challengerErrorPermille       = 250
)

func shouldValidatePCMChallenger(ranked []payloadEstimate, winnerIndex, actualBytes, rawBytes int) bool {
	if winnerIndex+1 >= len(ranked) {
		return false
	}
	winnerEstimate := ranked[winnerIndex].bytes
	runnerEstimate := ranked[winnerIndex+1].bytes
	closeEstimate := runnerEstimate <= winnerEstimate+winnerEstimate*challengerEstimateGapPermille/1000
	errorBytes := absInt(actualBytes - winnerEstimate)
	largeError := errorBytes*1000 >= maxInt(1, winnerEstimate)*challengerErrorPermille
	return closeEstimate || largeError || actualBytes >= rawBytes
}

func chooseEncodedPCMPlan(plans []encodedPCMPlan, policy SelectionMode) int {
	if len(plans) < 2 {
		return 0
	}
	if policy == SelectionSmallest || policy == SelectionFast {
		if plans[1].candidate.size() < plans[0].candidate.size() {
			return 1
		}
		return 0
	}
	firstCost := candidateCost(plans[0].candidate.algo)
	secondCost := candidateCost(plans[1].candidate.algo)
	cheap, expensive := 0, 1
	if secondCost < firstCost {
		cheap, expensive = 1, 0
	}
	if worthwhileUpgrade(plans[cheap].candidate.size(), plans[expensive].candidate.size(), candidateCost(plans[cheap].candidate.algo), candidateCost(plans[expensive].candidate.algo)) {
		return expensive
	}
	return cheap
}

// A cached discrete choice can stop fitting even without detectable drift.
// Ask the selector to replan instead of caching a raw fallback for many chunks.
func cachedDiscrete[T int16 | int32](samples []T) ([]byte, wire.Algo, EncodingPlan, error) {
	if payload, ok := columnar.Discrete(samples); ok {
		return payload, wire.AlgoColumnar, EncodingPlan{}, nil
	}
	return nil, 0, EncodingPlan{}, fmt.Errorf("discrete coding no longer competitive")
}

func encodeInt16PreferredWithPlan(samples []int16, preferred wire.Algo, sampleRate, segmentDurationSec float64, plan EncodingPlan) ([]byte, wire.Algo, EncodingPlan, error) {
	if preferred == wire.AlgoColumnar {
		return cachedDiscrete(samples)
	}
	if preferred == wire.AlgoLPCRice && plan.lpc != nil {
		prepared, err := lpcrice.PrepareInt16WithPlan(samples, plan.lpc)
		if err == nil {
			return prepared.Encode(), wire.AlgoLPCRice, EncodingPlan{lpc: prepared.Plan()}, nil
		}
	}
	payload, algo, err := EncodeInt16Preferred(samples, preferred, sampleRate, segmentDurationSec)
	return payload, algo, EncodingPlan{}, err
}

func encodeInt32PreferredWithPlan(samples []int32, preferred wire.Algo, sampleRate, segmentDurationSec float64, plan EncodingPlan) ([]byte, wire.Algo, EncodingPlan, error) {
	if preferred == wire.AlgoColumnar {
		return cachedDiscrete(samples)
	}
	if preferred == wire.AlgoLPCRice && plan.lpc != nil {
		prepared, err := lpcrice.PrepareInt32WithPlan(samples, plan.lpc)
		if err == nil {
			return prepared.Encode(), wire.AlgoLPCRice, EncodingPlan{lpc: prepared.Plan()}, nil
		}
	}
	payload, algo, err := EncodeInt32Preferred(samples, preferred, sampleRate, segmentDurationSec)
	return payload, algo, EncodingPlan{}, err
}

// EncodeInt16Preferred forces a previously selected algorithm. New storage
// writers should use AdaptiveSelector so profile drift and periodic audits can
// invalidate a cached winner safely.
func EncodeInt16Preferred(samples []int16, preferred wire.Algo, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	switch preferred {
	case wire.AlgoRANS:
		if data := rans.EncodeIfSmaller(samples, 0); data != nil {
			return data, wire.AlgoRANS, nil
		}
		return nil, 0, fmt.Errorf("rANS cannot improve the raw PCM size")
	case wire.AlgoColumnar:
		// Streaming selection only admits discrete coding. Broader shuffle
		// trials require the explicit ColumnarOptions archive API.
		if payload := columnar.BestDiscrete(samples, 16); payload != nil {
			return payload, wire.AlgoColumnar, nil
		}
		return raw.EncodeInt16(samples), wire.AlgoNone, nil
	case wire.AlgoSharedHuffman:
		if len(samples) < 1 || len(samples) > sharedhuffman.MaxSamples {
			return nil, 0, fmt.Errorf("invalid shared Huffman sample count")
		}
		values := make([]int32, len(samples))
		for i, v := range samples {
			values[i] = int32(v)
		}
		payload, err := sharedhuffman.Encode(values, 16, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoSharedHuffman, err
	case wire.AlgoNone:
		return raw.EncodeInt16(samples), wire.AlgoNone, nil
	case wire.AlgoDeltaBitPack:
		payload, err := deltabp.EncodeSegmentedInt16(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoDeltaBitPack, err
	case wire.AlgoLZ4:
		return EncodeInt16(samples, block.BlockCodecLZ4, sampleRate, segmentDurationSec)
	case wire.AlgoZstd:
		return EncodeInt16(samples, block.BlockCodecZstd, sampleRate, segmentDurationSec)
	case wire.AlgoPredictiveRice:
		payload, err := rice.EncodePredictiveRiceInt16(samples)
		return payload, wire.AlgoPredictiveRice, err
	case wire.AlgoLPCRice:
		payload, err := lpcrice.EncodeInt16(samples)
		return payload, wire.AlgoLPCRice, err
	case wire.AlgoFLAC:
		payload, err := flac.EncodeInt16(samples, sampleRate)
		return payload, wire.AlgoFLAC, err
	case wire.AlgoWavPack:
		payload, err := wavpack.EncodeInt16(samples, sampleRate)
		return payload, wire.AlgoWavPack, err
	case wire.AlgoAdaptivePCM:
		payload, err := adaptivepcm.EncodeInt16(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoAdaptivePCM, err
	default:
		return nil, 0, fmt.Errorf("unsupported preferred int16 algorithm %s", preferred)
	}
}

// EncodeInt32Preferred is the INT24-host equivalent of EncodeInt16Preferred.
func EncodeInt32Preferred(samples []int32, preferred wire.Algo, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	switch preferred {
	case wire.AlgoRANS:
		if data := rans.EncodeIfSmaller(samples, 0); data != nil {
			return data, wire.AlgoRANS, nil
		}
		return nil, 0, fmt.Errorf("rANS cannot improve the raw PCM size")
	case wire.AlgoColumnar:
		if payload := columnar.BestDiscrete(samples, 24); payload != nil {
			return payload, wire.AlgoColumnar, nil
		}
		payload, err := raw.EncodeInt24(samples)
		return payload, wire.AlgoNone, err
	case wire.AlgoSharedHuffman:
		payload, err := sharedhuffman.Encode(samples, 24, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoSharedHuffman, err
	case wire.AlgoNone:
		payload, err := raw.EncodeInt24(samples)
		return payload, wire.AlgoNone, err
	case wire.AlgoDeltaBitPack:
		payload, err := deltabp.EncodeSegmentedInt32(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoDeltaBitPack, err
	case wire.AlgoLZ4:
		return EncodeInt32(samples, block.BlockCodecLZ4, sampleRate, segmentDurationSec)
	case wire.AlgoZstd:
		return EncodeInt32(samples, block.BlockCodecZstd, sampleRate, segmentDurationSec)
	case wire.AlgoPredictiveRice:
		payload, err := rice.EncodePredictiveRiceInt32(samples)
		return payload, wire.AlgoPredictiveRice, err
	case wire.AlgoLPCRice:
		payload, err := lpcrice.EncodeInt32(samples)
		return payload, wire.AlgoLPCRice, err
	case wire.AlgoFLAC:
		payload, err := flac.EncodeInt24(samples, sampleRate)
		return payload, wire.AlgoFLAC, err
	case wire.AlgoWavPack:
		payload, err := wavpack.EncodeInt24(samples, sampleRate)
		return payload, wire.AlgoWavPack, err
	case wire.AlgoAdaptivePCM:
		payload, err := adaptivepcm.EncodeInt32(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoAdaptivePCM, err
	case wire.AlgoFrameBitPack:
		payload, err := framebp.FrameBitPackCompressInt32(samples)
		return payload, wire.AlgoFrameBitPack, err
	default:
		return nil, 0, fmt.Errorf("unsupported preferred int32 algorithm %s", preferred)
	}
}

func pickSmallestCandidate(candidates []pcmCandidate) ([]byte, wire.Algo, error) {
	best, _, err := pickAdaptiveCandidates(candidates, SelectionSmallest)
	return best.payload, best.algo, err
}

func pickAdaptiveCandidates(candidates []pcmCandidate, policy SelectionMode) (pcmCandidate, pcmCandidate, error) {
	if len(candidates) == 0 {
		return pcmCandidate{}, pcmCandidate{}, fmt.Errorf("no compression candidate produced a payload")
	}
	ordered := append([]pcmCandidate(nil), candidates...)
	if policy == SelectionBalanced {
		sort.SliceStable(ordered, func(i, j int) bool {
			left, right := candidateCost(ordered[i].algo), candidateCost(ordered[j].algo)
			if left == right {
				return len(ordered[i].payload) < len(ordered[j].payload)
			}
			return left < right
		})
	} else {
		sort.SliceStable(ordered, func(i, j int) bool { return len(ordered[i].payload) < len(ordered[j].payload) })
	}
	best := ordered[0]
	if policy == SelectionBalanced {
		for _, candidate := range ordered[1:] {
			if worthwhileUpgrade(len(best.payload), len(candidate.payload), candidateCost(best.algo), candidateCost(candidate.algo)) {
				best = candidate
			}
		}
	}
	runnerUp := best
	for _, candidate := range candidates {
		if candidate.algo != best.algo && (runnerUp.algo == best.algo || len(candidate.payload) < len(runnerUp.payload)) {
			runnerUp = candidate
		}
	}
	return best, runnerUp, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// EncodeInt16 在启用的 int16 PCM 候选中选择 payload 最短的一种。
//
// 调用链：
// - BlockCodecLZ4/Zstd: Delta+BitPack 分段编码，再包一层块压缩
// - BlockCodecSmallest: 画像估算后尝试包括 Predictive Rice、LPC-Rice、FLAC、WavPack 的优选方案
// - BlockCodecFLAC/WavPack: 直接走对应格式编码
//
// 返回的 wire.Algo 是最终解码路由号，调用方必须和 payload 一起保存。
func EncodeInt16(samples []int16, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	if block.IsAdaptive(blockCodec) {
		mode := selectionMode(blockCodec)
		profile := profileValuesForMode(samples, segment.SamplesForRate(sampleRate, segmentDurationSec), 2, mode)
		result, err := encodeInt16AdaptiveEstimated(samples, sampleRate, segmentDurationSec, profile, mode, wire.AlgoNone, estimateScales{})
		if err != nil {
			return nil, 0, err
		}
		payload, algo := archiveInt16(samples, mode, result.payload, result.algo)
		return payload, algo, nil
	}
	var candidates []pcmCandidate

	if blockCodec != block.BlockCodecFLAC && blockCodec != block.BlockCodecWavPack {
		segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
		delta, err := deltabp.EncodeSegmentedInt16(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err := block.Wrap(delta, wire.AlgoDeltaBitPack, blockCodec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{payload: p, algo: a})
	}

	if blockCodec == block.BlockCodecFLAC {
		if p, err := flac.EncodeInt16(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{payload: p, algo: wire.AlgoFLAC})
		}
	}
	if blockCodec == block.BlockCodecWavPack {
		if p, err := wavpack.EncodeInt16(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{payload: p, algo: wire.AlgoWavPack})
		}
	}

	return pickSmallestCandidate(candidates)
}

// EncodeInt32 在启用的 int32 候选中选择 payload 最短的一种。
// EEGDB 的 INT24 在线协议和 SSTable 中用 int32 承载，编码策略与 int16 类似。
func EncodeInt32(samples []int32, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	if block.IsAdaptive(blockCodec) {
		mode := selectionMode(blockCodec)
		profile := profileValuesForMode(samples, segment.SamplesForRate(sampleRate, segmentDurationSec), 3, mode)
		result, err := encodeInt32AdaptiveEstimated(samples, sampleRate, segmentDurationSec, profile, mode, wire.AlgoNone, estimateScales{})
		if err != nil {
			return nil, 0, err
		}
		payload, algo := refineResidual(samples, mode, result.payload, result.algo)
		return payload, algo, nil
	}
	var candidates []pcmCandidate

	if blockCodec != block.BlockCodecFLAC && blockCodec != block.BlockCodecWavPack {
		segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
		delta, err := deltabp.EncodeSegmentedInt32(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err := block.Wrap(delta, wire.AlgoDeltaBitPack, blockCodec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{payload: p, algo: a})
	}

	if blockCodec == block.BlockCodecFLAC {
		if p, err := flac.EncodeInt24(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{payload: p, algo: wire.AlgoFLAC})
		}
	}
	if blockCodec == block.BlockCodecWavPack {
		if p, err := wavpack.EncodeInt24(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{payload: p, algo: wire.AlgoWavPack})
		}
	}

	return pickSmallestCandidate(candidates)
}

// Keep the scalar selector history tied to its original candidates. An archive
// challenger must also beat the measured winner on every cache hit.
func archiveInt16(samples []int16, mode SelectionMode, payload []byte, algo wire.Algo) ([]byte, wire.Algo) {
	if mode == SelectionSmallest {
		if smaller := adaptivepcm.ArchiveInt16IfSmaller(samples, len(payload)); smaller != nil {
			payload, algo = smaller, wire.AlgoAdaptivePCM
		}
	}
	return refineResidual(samples, mode, payload, algo)
}

// Compete with the actual scalar winner, including on a selector cache hit.
// Keep its original predictor in the cache for the next independent block.
func refineResidual[T int16 | int32](samples []T, mode SelectionMode, payload []byte, algo wire.Algo) ([]byte, wire.Algo) {
	if mode == SelectionFast || len(samples) < 256 || len(payload) <= 20 {
		return payload, algo
	}
	if ranked := columnar.RankedIfSmaller(samples, len(payload)); ranked != nil {
		payload, algo = ranked, wire.AlgoColumnar
	}
	if mode == SelectionSmallest {
		if smaller := rans.EncodeIfSmaller(samples, len(payload)); smaller != nil {
			return smaller, wire.AlgoRANS
		}
	}
	return payload, algo
}

// Probe run/dictionary coding on fresh selections. The cached path already
// supports Columnar and invalidates it if both representations lose.
func considerDiscrete[T ~int16 | ~int32](samples []T, incumbent adaptivePCMResult) adaptivePCMResult {
	payload, ok := columnar.DiscreteIfSmaller(samples, len(incumbent.payload))
	if !ok {
		return incumbent
	}
	return adaptivePCMResult{payload: payload, algo: wire.AlgoColumnar, plannedAlgo: wire.AlgoColumnar,
		winnerBytes: len(payload), winnerEstimate: len(payload), decisionEstimate: len(payload), runnerUpBytes: len(incumbent.payload)}
}
