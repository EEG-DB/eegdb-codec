package strategy

import (
	"maps"
	"math"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/flac"
	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/columnar"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/raw"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

const negativeBundleExploreInterval = 16
const maxChunkChoices = 4096
const maxBundleChoices = 1024
const balancedMaxChunkAuditInterval = 64
const maxBundleAuditInterval = 64

type adaptiveChoice struct {
	ranked             rankedHistory
	algo               wire.Algo
	profile            SignalProfile
	uses               uint32
	lastEncodedBytes   int
	lastReferenceBytes int
	lastUse            uint64
	nextAudit          uint32
	estimateScales     estimateScales
	encodingPlan       EncodingPlan
}

type chunkChoiceKey struct {
	streamKey uint64
	dataType  wire.DataType
	samples   int
	rateBits  uint64
}

type bundleChoiceKey struct {
	dataType    wire.DataType
	count       int
	samples     int
	rateBits    uint64
	channelHash uint64
}

// AdaptiveSelector estimates every eligible adaptive candidate during exploration.
// Stable, non-drifted streams reuse the observed winner until their audit
// deadline, while raw and lightweight Delta baselines guard the fast path.
type AdaptiveSelector struct {
	chunks  map[chunkChoiceKey]adaptiveChoice
	bundles map[bundleChoiceKey]adaptiveChoice

	clock uint64
	mode  SelectionMode
}

// AdaptiveEncoding is one atomic selector decision and encoding result.
type AdaptiveEncoding struct {
	Payload        []byte
	Algo           wire.Algo
	Reused         bool
	Profile        SignalProfile
	Explored       bool
	PlannedAlgo    wire.Algo
	EstimatedBytes int
	RunnerUpBytes  int
}

func NewAdaptiveSelector(codec block.BlockCodec) *AdaptiveSelector {
	return &AdaptiveSelector{chunks: make(map[chunkChoiceKey]adaptiveChoice), bundles: make(map[bundleChoiceKey]adaptiveChoice), mode: selectionMode(codec)}
}

func (s *AdaptiveSelector) preferredChunk(key chunkChoiceKey, profile SignalProfile) (adaptiveChoice, bool) {
	choice, ok := s.chunks[key]
	if !ok || profileDrifted(choice.profile, profile) {
		return adaptiveChoice{}, false
	}
	if choice.nextAudit > 0 && choice.uses >= choice.nextAudit {
		return choice, false
	}
	return choice, true
}

func (s *AdaptiveSelector) observeChunk(key chunkChoiceKey, profile SignalProfile, algo, plannedAlgo wire.Algo, reused bool, winnerBytes, winnerEstimate, runnerUpBytes int, encodingPlan EncodingPlan) {
	choice, exists := s.chunks[key]
	if !exists && len(s.chunks) >= maxChunkChoices {
		s.evictOldestChunkChoice()
	}
	s.clock++
	choice.uses++
	choice.lastUse = s.clock
	if !reused {
		choice.estimateScales = observeEstimateScale(choice.estimateScales, plannedAlgo, winnerBytes, winnerEstimate)
	}
	algorithmChanged := exists && choice.algo != algo
	if !reused || algorithmChanged {
		choice.algo, choice.profile, choice.encodingPlan = algo, profile, encodingPlan
	} else {
		choice.profile = blendProfile(choice.profile, profile)
		if encodingPlan.lpc != nil {
			choice.encodingPlan = encodingPlan
		}
	}
	if !reused {
		choice.lastEncodedBytes, choice.lastReferenceBytes = winnerBytes, runnerUpBytes
		choice.nextAudit = choice.uses + chunkAuditIntervalWithJitter(winnerBytes, runnerUpBytes, s.mode, key.streamKey^uint64(key.samples))
	} else if algorithmChanged {
		choice.nextAudit = choice.uses + 16
	}
	s.chunks[key] = choice
}

// Keep the expensive scalar plan for periodic comparisons. Only bypass
// that work after two decisive wins on the same stable stream. A change
// in the measured rank cost or the input profile forces a new comparison.
type rankedHistory struct {
	wins, skipped   uint8
	bytes, baseline int
}

func (s *AdaptiveSelector) observeRanked(key chunkChoiceKey, previous rankedHistory, base int, payload []byte, algo wire.Algo) {
	if s.mode == SelectionFast {
		return
	}
	choice := s.chunks[key]
	choice.ranked = rankedHistory{}
	if algo == wire.AlgoColumnar && columnar.IsRanked(payload) && len(payload) <= base-base/4 {
		choice.ranked = rankedHistory{wins: min(2, previous.wins+1), bytes: len(payload), baseline: base}
	}
	s.chunks[key] = choice
}

func tryRanked[T int16 | int32](s *AdaptiveSelector, key chunkChoiceKey, choice adaptiveChoice, profile SignalProfile, x []T) (AdaptiveEncoding, bool) {
	h := choice.ranked
	if h.wins < 2 || h.skipped >= 7 {
		return AdaptiveEncoding{}, false
	}
	limit := min(h.bytes+h.bytes/8, h.baseline-h.baseline/8)
	payload := columnar.RankedIfSmaller(x, limit+1)
	if payload == nil || len(payload) < h.bytes-h.bytes/8 {
		return AdaptiveEncoding{}, false
	}
	s.clock++
	choice.lastUse = s.clock
	choice.uses++
	choice.ranked.skipped++
	s.chunks[key] = choice
	profile.archiveSavings = h.baseline - len(payload)
	return AdaptiveEncoding{Payload: payload, Algo: wire.AlgoColumnar, PlannedAlgo: wire.AlgoColumnar, Profile: profile, Reused: true}, true
}

// EncodeInt16 selects, encodes, and records a winner as one operation.
func (s *AdaptiveSelector) EncodeInt16(streamKey uint64, samples []int16, sampleRate float64) (AdaptiveEncoding, error) {
	key := chunkKey(streamKey, wire.DataTypeADC_RAW_INT16, len(samples), sampleRate)
	segmentSamples := segment.FrameSamples(sampleRate)
	profile := profileValuesForMode(samples, segmentSamples, 2, s.mode)
	choice, reuse := s.preferredChunk(key, profile)
	if reuse {
		if ranked, ok := tryRanked(s, key, choice, profile, samples); ok {
			return ranked, nil
		}
		payload, algo, encodingPlan, err := encodeInt16PreferredWithPlan(samples, choice.algo, sampleRate, choice.encodingPlan)
		if err == nil {
			payload, algo = enforceInt16Baselines(samples, payload, algo)
			reused := algo == choice.algo
			s.observeChunk(key, profile, algo, choice.algo, reused, len(payload), 0, choice.lastReferenceBytes, encodingPlan)
			before := len(payload)
			payload, algo = archiveInt16(samples, s.mode, payload, algo)
			profile.archiveSavings = before - len(payload)
			s.observeRanked(key, choice.ranked, before, payload, algo)
			return AdaptiveEncoding{Payload: payload, Algo: algo, Reused: reused, Profile: profile, PlannedAlgo: choice.algo}, nil
		}
	}
	result, err := encodeAdaptivePCM16(samples, sampleRate, profile, choice.algo, choice.estimateScales, s.mode)
	if err != nil {
		return AdaptiveEncoding{}, err
	}
	reused := reuse && result.algo == choice.algo
	s.observeChunk(key, profile, result.algo, result.plannedAlgo, reused, result.winnerBytes, result.winnerEstimate, result.runnerUpBytes, result.encodingPlan)
	result.payload, result.algo = archiveInt16(samples, s.mode, result.payload, result.algo)
	profile.archiveSavings = result.winnerBytes - len(result.payload)
	s.observeRanked(key, choice.ranked, result.winnerBytes, result.payload, result.algo)
	return AdaptiveEncoding{Payload: result.payload, Algo: result.algo, Reused: reused, Profile: profile, Explored: true, PlannedAlgo: result.plannedAlgo, EstimatedBytes: result.decisionEstimate, RunnerUpBytes: result.runnerUpBytes}, nil
}

// EncodeInt32 is the INT24-host equivalent of EncodeInt16.
func (s *AdaptiveSelector) EncodeInt32(streamKey uint64, samples []int32, sampleRate float64) (AdaptiveEncoding, error) {
	key := chunkKey(streamKey, wire.DataTypeADC_RAW_INT24, len(samples), sampleRate)
	segmentSamples := segment.FrameSamples(sampleRate)
	profile := profileValuesForMode(samples, segmentSamples, 3, s.mode)
	choice, reuse := s.preferredChunk(key, profile)
	if reuse {
		if ranked, ok := tryRanked(s, key, choice, profile, samples); ok {
			return ranked, nil
		}
		payload, algo, encodingPlan, err := encodeInt32PreferredWithPlan(samples, choice.algo, sampleRate, choice.encodingPlan)
		if err == nil {
			payload, algo = enforceInt32Baselines(samples, payload, algo)
			reused := algo == choice.algo
			s.observeChunk(key, profile, algo, choice.algo, reused, len(payload), 0, choice.lastReferenceBytes, encodingPlan)
			before := len(payload)
			payload, algo = refineResidual(samples, s.mode, payload, algo)
			s.observeRanked(key, choice.ranked, before, payload, algo)
			return AdaptiveEncoding{Payload: payload, Algo: algo, Reused: reused, Profile: profile, PlannedAlgo: choice.algo}, nil
		}
	}
	result, err := encodeAdaptivePCM32(samples, sampleRate, profile, choice.algo, choice.estimateScales, s.mode)
	if err != nil {
		return AdaptiveEncoding{}, err
	}
	reused := reuse && result.algo == choice.algo
	s.observeChunk(key, profile, result.algo, result.plannedAlgo, reused, result.winnerBytes, result.winnerEstimate, result.runnerUpBytes, result.encodingPlan)
	result.payload, result.algo = refineResidual(samples, s.mode, result.payload, result.algo)
	s.observeRanked(key, choice.ranked, result.winnerBytes, result.payload, result.algo)
	return AdaptiveEncoding{Payload: result.payload, Algo: result.algo, Reused: reused, Profile: profile, Explored: true, PlannedAlgo: result.plannedAlgo, EstimatedBytes: result.decisionEstimate, RunnerUpBytes: result.runnerUpBytes}, nil
}

func (s *AdaptiveSelector) TryCachedBundleInt16WithProfiles(ids []uint16, channels [][]int16, profiles []SignalProfile, sampleRate float64, maxEncodedBytes int) (result BundleEncoding, decided bool, err error) {
	if !canTryBundleCache(s, wire.DataTypeADC_RAW_INT16, ids, channels, sampleRate, maxEncodedBytes) {
		return BundleEncoding{}, false, nil
	}
	return s.tryCachedBundleInt16(ids, channels, profileBundleFromProfilesWithSearch(channels, profiles, graphSearchForMode(s.mode)), sampleRate, maxEncodedBytes)
}

func (s *AdaptiveSelector) TryCachedBundleInt32WithProfiles(ids []uint16, channels [][]int32, profiles []SignalProfile, sampleRate float64, maxEncodedBytes int) (result BundleEncoding, decided bool, err error) {
	if !canTryBundleCache(s, wire.DataTypeADC_RAW_INT24, ids, channels, sampleRate, maxEncodedBytes) {
		return BundleEncoding{}, false, nil
	}
	return s.tryCachedBundleInt32(ids, channels, profileBundleFromProfilesWithSearch(channels, profiles, graphSearchForMode(s.mode)), sampleRate, maxEncodedBytes)
}

func (s *AdaptiveSelector) ExploreBundleInt16WithProfiles(ids []uint16, channels [][]int16, profiles []SignalProfile, sampleRate float64, maxEncodedBytes int) (BundleEncoding, error) {
	return s.exploreBundleInt16(ids, channels, profileBundleFromProfilesWithSearch(channels, profiles, graphSearchForMode(s.mode)), sampleRate, maxEncodedBytes)
}

func (s *AdaptiveSelector) ExploreBundleInt32WithProfiles(ids []uint16, channels [][]int32, profiles []SignalProfile, sampleRate float64, maxEncodedBytes int) (BundleEncoding, error) {
	return s.exploreBundleInt32(ids, channels, profileBundleFromProfilesWithSearch(channels, profiles, graphSearchForMode(s.mode)), sampleRate, maxEncodedBytes)
}

func encodeAdaptivePCM16(samples []int16, sampleRate float64, profile SignalProfile, preferred wire.Algo, scales estimateScales, policy SelectionMode) (adaptivePCMResult, error) {
	return encodeInt16AdaptiveEstimated(samples, sampleRate, profile, policy, preferred, scales)
}

func encodeAdaptivePCM32(samples []int32, sampleRate float64, profile SignalProfile, preferred wire.Algo, scales estimateScales, policy SelectionMode) (adaptivePCMResult, error) {
	return encodeInt32AdaptiveEstimated(samples, sampleRate, profile, policy, preferred, scales)
}

func observeEstimateScale(scales estimateScales, algo wire.Algo, actualBytes, estimatedBytes int) estimateScales {
	slot := int(algo)
	if slot < 0 || slot >= len(scales) || actualBytes <= 0 || estimatedBytes <= 0 {
		return scales
	}
	ratio := actualBytes * 1000 / estimatedBytes
	ratio = minInt(4000, maxInt(250, ratio))
	if scales[slot] == 0 {
		scales[slot] = uint16(ratio)
	} else {
		scales[slot] = uint16((3*int(scales[slot]) + ratio) / 4)
	}
	return scales
}

func chunkKey(streamKey uint64, dataType wire.DataType, samples int, sampleRate float64) chunkChoiceKey {
	return chunkChoiceKey{streamKey: streamKey, dataType: dataType, samples: samples, rateBits: math.Float64bits(sampleRate)}
}

func (s *AdaptiveSelector) evictOldestChunkChoice() {
	var oldestKey chunkChoiceKey
	var oldestUse uint64
	first := true
	for key, choice := range s.chunks {
		if first || choice.lastUse < oldestUse {
			oldestKey, oldestUse, first = key, choice.lastUse, false
		}
	}
	if !first {
		delete(s.chunks, oldestKey)
	}
}

func enforceInt16Baselines(samples []int16, payload []byte, algo wire.Algo) ([]byte, wire.Algo) {
	if algo == wire.AlgoNone {
		return payload, algo
	}
	if len(payload) >= len(samples)*2 {
		payload, algo = raw.EncodeInt16(samples), wire.AlgoNone
	}
	if algo != wire.AlgoNone && algo != wire.AlgoDeltaBitPack && algo != wire.AlgoLZ4 && algo != wire.AlgoZstd {
		if delta, err := deltabp.EncodeIfSmaller(samples, len(payload)); err == nil && delta != nil {
			payload, algo = delta, wire.AlgoDeltaBitPack
		}
	}
	return payload, algo
}

func enforceInt32Baselines(samples []int32, payload []byte, algo wire.Algo) ([]byte, wire.Algo) {
	if algo == wire.AlgoNone {
		return payload, algo
	}
	if len(payload) >= len(samples)*3 {
		if rawPayload, err := raw.EncodeInt24(samples); err == nil {
			payload, algo = rawPayload, wire.AlgoNone
		}
	}
	if algo != wire.AlgoNone && algo != wire.AlgoDeltaBitPack && algo != wire.AlgoLZ4 && algo != wire.AlgoZstd {
		if delta, err := deltabp.EncodeIfSmaller(samples, len(payload)); err == nil && delta != nil {
			payload, algo = delta, wire.AlgoDeltaBitPack
		}
	}
	return payload, algo
}

func (s *AdaptiveSelector) preferredBundle(key bundleChoiceKey, profile SignalProfile, maxEncodedBytes int) (wire.Algo, bool) {
	choice, ok := s.bundles[key]
	if !ok || (choice.nextAudit > 0 && choice.uses >= choice.nextAudit) || profileDrifted(choice.profile, profile) {
		return wire.AlgoNone, false
	}
	if choice.algo == wire.AlgoNone && referenceBudgetDrifted(choice.lastReferenceBytes, maxEncodedBytes) {
		return wire.AlgoNone, false
	}
	return choice.algo, true
}

func (s *AdaptiveSelector) observeBundle(key bundleChoiceKey, profile SignalProfile, algo wire.Algo, reused bool, encodedBytes, referenceBytes int) {
	choice, exists := s.bundles[key]
	if !exists && len(s.bundles) >= maxBundleChoices {
		s.evictOldestBundleChoice()
	}
	s.clock++
	choice.uses++
	choice.lastUse = s.clock
	if !reused || choice.algo != algo {
		choice.algo, choice.profile = algo, profile
	} else {
		choice.profile = blendProfile(choice.profile, profile)
	}
	choice.lastEncodedBytes = encodedBytes
	choice.lastReferenceBytes = referenceBytes
	if !reused {
		interval := uint32(negativeBundleExploreInterval)
		if algo != wire.AlgoNone {
			interval = min(auditInterval(encodedBytes, referenceBytes), maxBundleAuditInterval)
			interval = addAuditJitter(interval, key.channelHash^uint64(key.samples))
		}
		choice.nextAudit = choice.uses + interval
	}
	s.bundles[key] = choice
}

func (s *AdaptiveSelector) evictOldestBundleChoice() {
	var oldestKey bundleChoiceKey
	var oldestUse uint64
	first := true
	for key, choice := range s.bundles {
		if first || choice.lastUse < oldestUse {
			oldestKey, oldestUse, first = key, choice.lastUse, false
		}
	}
	if !first {
		delete(s.bundles, oldestKey)
	}
}

func canTryBundleCache[T ~int16 | ~int32](s *AdaptiveSelector, dataType wire.DataType, ids []uint16, channels [][]T, rate float64, budget int) bool {
	if len(channels) == 0 || len(ids) != len(channels) || budget <= 0 {
		return false
	}
	choice, ok := s.bundles[bundleKey(dataType, ids, len(channels[0]), rate)]
	return ok && (choice.nextAudit == 0 || choice.uses < choice.nextAudit) &&
		(choice.algo != wire.AlgoNone || !referenceBudgetDrifted(choice.lastReferenceBytes, budget))
}

// TryCachedBundleInt16 reuses stable decisions against the current budget.
func (s *AdaptiveSelector) TryCachedBundleInt16(ids []uint16, channels [][]int16, sampleRate float64, maxEncodedBytes int) (result BundleEncoding, decided bool, err error) {
	if !canTryBundleCache(s, wire.DataTypeADC_RAW_INT16, ids, channels, sampleRate, maxEncodedBytes) {
		return BundleEncoding{}, false, nil
	}
	return s.tryCachedBundleInt16(ids, channels, profileBundleWithSearch(channels, graphSearchForMode(s.mode)), sampleRate, maxEncodedBytes)
}

func (s *AdaptiveSelector) tryCachedBundleInt16(ids []uint16, channels [][]int16, profile SignalProfile, sampleRate float64, maxEncodedBytes int) (result BundleEncoding, decided bool, err error) {
	if len(channels) == 0 || len(ids) != len(channels) || maxEncodedBytes <= 0 {
		return BundleEncoding{}, false, nil
	}
	key := bundleKey(wire.DataTypeADC_RAW_INT16, ids, len(channels[0]), sampleRate)
	preferred, reuse := s.preferredBundle(key, profile, maxEncodedBytes)
	if !reuse {
		return BundleEncoding{}, false, nil
	}
	if preferred == wire.AlgoNone {
		s.observeBundle(key, profile, wire.AlgoNone, true, 0, maxEncodedBytes)
		return BundleEncoding{}, true, nil
	}
	choice := s.bundles[key]
	if choice.lastEncodedBytes > 0 && worthwhileUpgrade(maxEncodedBytes, choice.lastEncodedBytes, 0, candidateCost(preferred)) {
		payload, encodeErr := encodeBundleInt16(channels, ids, sampleRate, preferred, graphSearchForMode(s.mode))
		actualBytes := len(payload) + len(ids)*flac.BundleChannelDescSize
		if encodeErr == nil && len(payload) > 0 && worthwhileUpgrade(maxEncodedBytes, actualBytes, 0, candidateCost(preferred)) {
			s.observeBundle(key, profile, preferred, true, actualBytes, maxEncodedBytes)
			return BundleEncoding{Payload: payload, Algo: preferred, Used: true}, true, nil
		}
	}
	result, err = encodeAdaptiveBundleInt16WithProfile(channels, ids, sampleRate, adaptiveBlockCodec(s.mode), preferred, maxEncodedBytes, s.mode, profile)
	if err != nil {
		return BundleEncoding{}, false, err
	}
	encodedBytes := bundleEncodedBytes(result, len(ids))
	selected := wire.AlgoNone
	if result.Used {
		selected = result.Algo
	}
	s.observeBundle(key, profile, selected, selected == preferred, encodedBytes, maxEncodedBytes)
	return result, true, nil
}

// TryCachedBundleInt32 is the INT24-host equivalent.
func (s *AdaptiveSelector) TryCachedBundleInt32(ids []uint16, channels [][]int32, sampleRate float64, maxEncodedBytes int) (result BundleEncoding, decided bool, err error) {
	if !canTryBundleCache(s, wire.DataTypeADC_RAW_INT24, ids, channels, sampleRate, maxEncodedBytes) {
		return BundleEncoding{}, false, nil
	}
	return s.tryCachedBundleInt32(ids, channels, profileBundleWithSearch(channels, graphSearchForMode(s.mode)), sampleRate, maxEncodedBytes)
}

func (s *AdaptiveSelector) tryCachedBundleInt32(ids []uint16, channels [][]int32, profile SignalProfile, sampleRate float64, maxEncodedBytes int) (result BundleEncoding, decided bool, err error) {
	if len(channels) == 0 || len(ids) != len(channels) || maxEncodedBytes <= 0 {
		return BundleEncoding{}, false, nil
	}
	key := bundleKey(wire.DataTypeADC_RAW_INT24, ids, len(channels[0]), sampleRate)
	preferred, reuse := s.preferredBundle(key, profile, maxEncodedBytes)
	if !reuse {
		return BundleEncoding{}, false, nil
	}
	if preferred == wire.AlgoNone {
		s.observeBundle(key, profile, wire.AlgoNone, true, 0, maxEncodedBytes)
		return BundleEncoding{}, true, nil
	}
	choice := s.bundles[key]
	if choice.lastEncodedBytes > 0 && worthwhileUpgrade(maxEncodedBytes, choice.lastEncodedBytes, 0, candidateCost(preferred)) {
		payload, encodeErr := encodeBundleInt24(channels, ids, sampleRate, preferred, graphSearchForMode(s.mode))
		actualBytes := len(payload) + len(ids)*flac.BundleChannelDescSize
		if encodeErr == nil && len(payload) > 0 && worthwhileUpgrade(maxEncodedBytes, actualBytes, 0, candidateCost(preferred)) {
			s.observeBundle(key, profile, preferred, true, actualBytes, maxEncodedBytes)
			return BundleEncoding{Payload: payload, Algo: preferred, Used: true}, true, nil
		}
	}
	result, err = encodeAdaptiveBundleInt24WithProfile(channels, ids, sampleRate, adaptiveBlockCodec(s.mode), preferred, maxEncodedBytes, s.mode, profile)
	if err != nil {
		return BundleEncoding{}, false, err
	}
	encodedBytes := bundleEncodedBytes(result, len(ids))
	selected := wire.AlgoNone
	if result.Used {
		selected = result.Algo
	}
	s.observeBundle(key, profile, selected, selected == preferred, encodedBytes, maxEncodedBytes)
	return result, true, nil
}

// ExploreBundleInt16 estimates eligible bundle codecs against a previously
// encoded separate-channel budget, encodes one winner, and records the result.
func (s *AdaptiveSelector) ExploreBundleInt16(ids []uint16, channels [][]int16, sampleRate float64, maxEncodedBytes int) (BundleEncoding, error) {
	return s.exploreBundleInt16(ids, channels, profileBundleWithSearch(channels, graphSearchForMode(s.mode)), sampleRate, maxEncodedBytes)
}

func (s *AdaptiveSelector) exploreBundleInt16(ids []uint16, channels [][]int16, profile SignalProfile, sampleRate float64, maxEncodedBytes int) (BundleEncoding, error) {
	if len(channels) == 0 || len(ids) != len(channels) {
		return BundleEncoding{}, nil
	}
	key := bundleKey(wire.DataTypeADC_RAW_INT16, ids, len(channels[0]), sampleRate)
	preferred, _ := s.preferredBundle(key, profile, maxEncodedBytes)
	result, err := encodeAdaptiveBundleInt16WithProfile(channels, ids, sampleRate, adaptiveBlockCodec(s.mode), preferred, maxEncodedBytes, s.mode, profile)
	if err == nil {
		encodedBytes := bundleEncodedBytes(result, len(ids))
		s.observeBundle(key, profile, result.Algo, false, encodedBytes, maxEncodedBytes)
	}
	return result, err
}

// ExploreBundleInt32 is the INT24-host equivalent.
func (s *AdaptiveSelector) ExploreBundleInt32(ids []uint16, channels [][]int32, sampleRate float64, maxEncodedBytes int) (BundleEncoding, error) {
	return s.exploreBundleInt32(ids, channels, profileBundleWithSearch(channels, graphSearchForMode(s.mode)), sampleRate, maxEncodedBytes)
}

func (s *AdaptiveSelector) exploreBundleInt32(ids []uint16, channels [][]int32, profile SignalProfile, sampleRate float64, maxEncodedBytes int) (BundleEncoding, error) {
	if len(channels) == 0 || len(ids) != len(channels) {
		return BundleEncoding{}, nil
	}
	key := bundleKey(wire.DataTypeADC_RAW_INT24, ids, len(channels[0]), sampleRate)
	preferred, _ := s.preferredBundle(key, profile, maxEncodedBytes)
	result, err := encodeAdaptiveBundleInt24WithProfile(channels, ids, sampleRate, adaptiveBlockCodec(s.mode), preferred, maxEncodedBytes, s.mode, profile)
	if err == nil {
		encodedBytes := bundleEncodedBytes(result, len(ids))
		s.observeBundle(key, profile, result.Algo, false, encodedBytes, maxEncodedBytes)
	}
	return result, err
}

func bundleEncodedBytes(result BundleEncoding, channelCount int) int {
	if !result.Used {
		return 0
	}
	return len(result.Payload) + channelCount*flac.BundleChannelDescSize
}

func referenceBudgetDrifted(previous, current int) bool {
	if previous <= 0 || current <= 0 {
		return previous != current
	}
	delta := previous - current
	if delta < 0 {
		delta = -delta
	}
	return delta*100 > previous*5
}

func auditInterval(winnerBytes, runnerUpBytes int) uint32 {
	if winnerBytes <= 0 || runnerUpBytes <= winnerBytes {
		return 16
	}
	savingsPermille := 1000 * (runnerUpBytes - winnerBytes) / runnerUpBytes
	switch {
	case savingsPermille < 20:
		return 16
	case savingsPermille < 50:
		return 64
	case savingsPermille < 150:
		return 256
	default:
		return 1024
	}
}

func auditIntervalWithJitter(winnerBytes, runnerUpBytes int, hash uint64) uint32 {
	interval := auditInterval(winnerBytes, runnerUpBytes)
	return addAuditJitter(interval, hash)
}

func chunkAuditIntervalWithJitter(winnerBytes, runnerUpBytes int, mode SelectionMode, hash uint64) uint32 {
	interval := auditInterval(winnerBytes, runnerUpBytes)
	if mode == SelectionBalanced && interval > balancedMaxChunkAuditInterval {
		interval = balancedMaxChunkAuditInterval
	}
	return addAuditJitter(interval, hash)
}

func addAuditJitter(interval uint32, hash uint64) uint32 {
	window := interval / 8
	if window == 0 {
		return interval
	}
	return interval + uint32(hash%uint64(window+1))
}

func bundleKey(dataType wire.DataType, ids []uint16, samples int, rate float64) bundleChoiceKey {
	hash := uint64(1469598103934665603)
	for _, id := range ids {
		hash ^= uint64(id)
		hash *= 1099511628211
	}
	return bundleChoiceKey{dataType: dataType, count: len(ids), samples: samples, rateBits: math.Float64bits(rate), channelHash: hash}
}

// Clone isolates trial decisions, audit counters and learned costs.
// Cached LPC plans are immutable after construction.
func (s *AdaptiveSelector) Clone() *AdaptiveSelector {
	c := *s
	c.chunks = maps.Clone(s.chunks)
	c.bundles = maps.Clone(s.bundles)
	return &c
}

// SelectBundleInt16WithProfiles shares one joint profile across reuse and exploration.
func (s *AdaptiveSelector) SelectBundleInt16WithProfiles(ids []uint16, channels [][]int16, profiles []SignalProfile, rate float64, budget int, audit bool) (BundleEncoding, error) {
	// A scalar improvement must not prune a previously eligible graph or
	// change the reference budget learned by the bundle cache. Still enforce
	// the smaller, actual budget (including descriptors) before returning.
	trialBudget := budget
	if s.mode == SelectionSmallest && budget > 0 && len(profiles) == len(channels) {
		for _, profile := range profiles {
			if profile.archiveSavings > math.MaxInt-trialBudget {
				return BundleEncoding{}, nil
			}
			trialBudget += profile.archiveSavings
		}
	}
	result, err := s.selectInt16Bundle(ids, channels, profiles, rate, trialBudget, audit)
	if err == nil && result.Used && bundleEncodedBytes(result, len(ids)) >= budget {
		return BundleEncoding{}, nil
	}
	return result, err
}

func (s *AdaptiveSelector) selectInt16Bundle(ids []uint16, channels [][]int16, profiles []SignalProfile, rate float64, budget int, audit bool) (BundleEncoding, error) {
	p := profileBundleFromProfilesWithSearch(channels, profiles, graphSearchForMode(s.mode))
	if !audit && canTryBundleCache(s, wire.DataTypeADC_RAW_INT16, ids, channels, rate, budget) {
		if result, decided, err := s.tryCachedBundleInt16(ids, channels, p, rate, budget); decided || err != nil {
			return result, err
		}
	}
	return s.exploreBundleInt16(ids, channels, p, rate, budget)
}

// SelectBundleInt32WithProfiles shares one joint profile across reuse and exploration.
func (s *AdaptiveSelector) SelectBundleInt32WithProfiles(ids []uint16, channels [][]int32, profiles []SignalProfile, rate float64, budget int, audit bool) (BundleEncoding, error) {
	p := profileBundleFromProfilesWithSearch(channels, profiles, graphSearchForMode(s.mode))
	if !audit && canTryBundleCache(s, wire.DataTypeADC_RAW_INT24, ids, channels, rate, budget) {
		if result, decided, err := s.tryCachedBundleInt32(ids, channels, p, rate, budget); decided || err != nil {
			return result, err
		}
	}
	return s.exploreBundleInt32(ids, channels, p, rate, budget)
}
