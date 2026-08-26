package strategy

import (
	"math"
	"math/bits"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/format/flac"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/raw"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

const negativeBundleExploreInterval = 16
const maxChunkChoices = 4096

type signalProfile struct {
	rangeBits, deltaBits                             uint8
	zeroPermille, secondRatioPermille, crossPermille uint16
}

type adaptiveChoice struct {
	algo               wire.Algo
	profile            signalProfile
	uses               uint32
	lastEncodedBytes   int
	lastReferenceBytes int
	lastUse            uint64
	nextAudit          uint32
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

// AdaptiveSelector caches exhaustive Best winners while the signal profile is
// stable. It owns compression-policy state; storage callers only provide a
// stable stream key and samples.
type AdaptiveSelector struct {
	chunks             map[chunkChoiceKey]adaptiveChoice
	bundles            map[bundleChoiceKey]adaptiveChoice
	segmentDurationSec float64
	clock              uint64
	policy             BestPolicy
	maxConcurrency     int
}

// AdaptiveEncoding is one atomic selector decision and encoding result.
type AdaptiveEncoding struct {
	Payload []byte
	Algo    wire.Algo
	Reused  bool
}

func NewAdaptiveSelector(segmentDurationSec float64) *AdaptiveSelector {
	return NewAdaptiveSelectorWithOptions(segmentDurationSec, BestPolicySmallest, 0)
}

func NewAdaptiveSelectorWithOptions(segmentDurationSec float64, policy BestPolicy, maxConcurrency int) *AdaptiveSelector {
	return &AdaptiveSelector{chunks: make(map[chunkChoiceKey]adaptiveChoice), bundles: make(map[bundleChoiceKey]adaptiveChoice), segmentDurationSec: segmentDurationSec, policy: policy, maxConcurrency: maxConcurrency}
}

func (s *AdaptiveSelector) preferredChunk(key chunkChoiceKey, profile signalProfile) (wire.Algo, bool) {
	choice, ok := s.chunks[key]
	if !ok || (choice.nextAudit > 0 && choice.uses >= choice.nextAudit) || profileDrifted(choice.profile, profile) {
		return wire.AlgoNone, false
	}
	return choice.algo, true
}

func (s *AdaptiveSelector) observeChunk(key chunkChoiceKey, profile signalProfile, algo wire.Algo, reused bool, winnerBytes, runnerUpBytes int) {
	choice, exists := s.chunks[key]
	if !exists && len(s.chunks) >= maxChunkChoices {
		s.evictOldestChunkChoice()
	}
	s.clock++
	choice.uses++
	choice.lastUse = s.clock
	algorithmChanged := exists && choice.algo != algo
	if !reused || algorithmChanged {
		choice.algo, choice.profile = algo, profile
	} else {
		choice.profile = blendProfile(choice.profile, profile)
	}
	if !reused {
		choice.lastEncodedBytes, choice.lastReferenceBytes = winnerBytes, runnerUpBytes
		choice.nextAudit = choice.uses + auditIntervalWithJitter(winnerBytes, runnerUpBytes, key.streamKey^uint64(key.samples))
	} else if algorithmChanged {
		choice.nextAudit = choice.uses + 16
	}
	s.chunks[key] = choice
}

// EncodeInt16 selects, encodes, and records a winner as one operation.
func (s *AdaptiveSelector) EncodeInt16(streamKey uint64, samples []int16, sampleRate float64) (AdaptiveEncoding, error) {
	key := chunkKey(streamKey, wire.DataTypeADC_RAW_INT16, len(samples), sampleRate)
	profile := profileValues(samples)
	preferred, reuse := s.preferredChunk(key, profile)
	payload, algo, reused, winnerBytes, runnerUpBytes, err := encodeAdaptivePCM16(samples, sampleRate, s.segmentDurationSec, preferred, reuse, s.policy, s.maxConcurrency)
	if err != nil {
		return AdaptiveEncoding{}, err
	}
	s.observeChunk(key, profile, algo, reused, winnerBytes, runnerUpBytes)
	return AdaptiveEncoding{Payload: payload, Algo: algo, Reused: reused}, nil
}

// EncodeInt32 is the INT24-host equivalent of EncodeInt16.
func (s *AdaptiveSelector) EncodeInt32(streamKey uint64, samples []int32, sampleRate float64) (AdaptiveEncoding, error) {
	key := chunkKey(streamKey, wire.DataTypeADC_RAW_INT24, len(samples), sampleRate)
	profile := profileValues(samples)
	preferred, reuse := s.preferredChunk(key, profile)
	payload, algo, reused, winnerBytes, runnerUpBytes, err := encodeAdaptivePCM32(samples, sampleRate, s.segmentDurationSec, preferred, reuse, s.policy, s.maxConcurrency)
	if err != nil {
		return AdaptiveEncoding{}, err
	}
	s.observeChunk(key, profile, algo, reused, winnerBytes, runnerUpBytes)
	return AdaptiveEncoding{Payload: payload, Algo: algo, Reused: reused}, nil
}

func encodeAdaptivePCM16(samples []int16, sampleRate, segmentDurationSec float64, preferred wire.Algo, reuse bool, policy BestPolicy, maxConcurrency int) ([]byte, wire.Algo, bool, int, int, error) {
	if reuse {
		if payload, algo, err := EncodeInt16Preferred(samples, preferred, sampleRate, segmentDurationSec); err == nil {
			payload, algo = enforceInt16Baselines(samples, sampleRate, segmentDurationSec, payload, algo)
			return payload, algo, true, 0, 0, nil
		}
	}
	result, err := encodeInt16BestDetailedWithOptions(samples, sampleRate, segmentDurationSec, policy, maxConcurrency)
	return result.payload, result.algo, false, result.winnerBytes, result.runnerUpBytes, err
}

func encodeAdaptivePCM32(samples []int32, sampleRate, segmentDurationSec float64, preferred wire.Algo, reuse bool, policy BestPolicy, maxConcurrency int) ([]byte, wire.Algo, bool, int, int, error) {
	if reuse {
		if payload, algo, err := EncodeInt32Preferred(samples, preferred, sampleRate, segmentDurationSec); err == nil {
			payload, algo = enforceInt32Baselines(samples, sampleRate, segmentDurationSec, payload, algo)
			return payload, algo, true, 0, 0, nil
		}
	}
	result, err := encodeInt32BestDetailedWithOptions(samples, sampleRate, segmentDurationSec, policy, maxConcurrency)
	return result.payload, result.algo, false, result.winnerBytes, result.runnerUpBytes, err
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

func enforceInt16Baselines(samples []int16, sampleRate, segmentDurationSec float64, payload []byte, algo wire.Algo) ([]byte, wire.Algo) {
	if len(payload) >= len(samples)*2 {
		payload, algo = raw.EncodeInt16(samples), wire.AlgoNone
	}
	if algo != wire.AlgoNone && algo != wire.AlgoDeltaBitPack && algo != wire.AlgoLZ4 && algo != wire.AlgoZstd {
		if delta, deltaAlgo, err := EncodeInt16Preferred(samples, wire.AlgoDeltaBitPack, sampleRate, segmentDurationSec); err == nil && len(delta) < len(payload) {
			payload, algo = delta, deltaAlgo
		}
	}
	return payload, algo
}

func enforceInt32Baselines(samples []int32, sampleRate, segmentDurationSec float64, payload []byte, algo wire.Algo) ([]byte, wire.Algo) {
	if len(payload) >= len(samples)*3 {
		if rawPayload, err := raw.EncodeInt24(samples); err == nil {
			payload, algo = rawPayload, wire.AlgoNone
		}
	}
	if algo != wire.AlgoNone && algo != wire.AlgoDeltaBitPack && algo != wire.AlgoLZ4 && algo != wire.AlgoZstd {
		if delta, deltaAlgo, err := EncodeInt32Preferred(samples, wire.AlgoDeltaBitPack, sampleRate, segmentDurationSec); err == nil && len(delta) < len(payload) {
			payload, algo = delta, deltaAlgo
		}
	}
	return payload, algo
}

func (s *AdaptiveSelector) preferredBundle(key bundleChoiceKey, profile signalProfile, maxEncodedBytes int) (wire.Algo, bool) {
	choice, ok := s.bundles[key]
	if !ok || (choice.nextAudit > 0 && choice.uses >= choice.nextAudit) || profileDrifted(choice.profile, profile) {
		return wire.AlgoNone, false
	}
	if choice.algo == wire.AlgoNone && referenceBudgetDrifted(choice.lastReferenceBytes, maxEncodedBytes) {
		return wire.AlgoNone, false
	}
	return choice.algo, true
}

func (s *AdaptiveSelector) observeBundle(key bundleChoiceKey, profile signalProfile, algo wire.Algo, reused bool, encodedBytes, referenceBytes int) {
	choice := s.bundles[key]
	choice.uses++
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
			interval = auditIntervalWithJitter(encodedBytes, referenceBytes, key.channelHash^uint64(key.samples))
		}
		choice.nextAudit = choice.uses + interval
	}
	s.bundles[key] = choice
}

// TryCachedBundleInt16 uses a stable cached decision without evaluating the
// separate-channel path. decided is false when the caller must explore.
func (s *AdaptiveSelector) TryCachedBundleInt16(ids []uint16, channels [][]int16, sampleRate float64, maxEncodedBytes int) (result BundleEncoding, decided bool, err error) {
	if len(channels) == 0 || len(ids) != len(channels) || maxEncodedBytes <= 0 {
		return BundleEncoding{}, false, nil
	}
	key := bundleKey(wire.DataTypeADC_RAW_INT16, ids, len(channels[0]), sampleRate)
	profile := profileBundle(channels)
	preferred, reuse := s.preferredBundle(key, profile, maxEncodedBytes)
	if !reuse {
		return BundleEncoding{}, false, nil
	}
	if preferred == wire.AlgoNone {
		s.observeBundle(key, profile, wire.AlgoNone, true, 0, maxEncodedBytes)
		return BundleEncoding{}, true, nil
	}
	payload, err := encodeBundleInt16(channels, ids, sampleRate, preferred)
	if err != nil || len(payload) == 0 {
		return BundleEncoding{}, false, nil
	}
	encodedBytes := len(payload) + len(ids)*flac.BundleChannelDescSize
	if encodedBytes >= maxEncodedBytes || (s.policy == BestPolicyBalanced && !worthwhileUpgrade(maxEncodedBytes, encodedBytes)) {
		return BundleEncoding{}, false, nil
	}
	s.observeBundle(key, profile, preferred, true, encodedBytes, maxEncodedBytes)
	return BundleEncoding{Payload: payload, Algo: preferred, Used: true}, true, nil
}

// TryCachedBundleInt32 is the INT24-host equivalent.
func (s *AdaptiveSelector) TryCachedBundleInt32(ids []uint16, channels [][]int32, sampleRate float64, maxEncodedBytes int) (result BundleEncoding, decided bool, err error) {
	if len(channels) == 0 || len(ids) != len(channels) || maxEncodedBytes <= 0 {
		return BundleEncoding{}, false, nil
	}
	key := bundleKey(wire.DataTypeADC_RAW_INT24, ids, len(channels[0]), sampleRate)
	profile := profileBundle(channels)
	preferred, reuse := s.preferredBundle(key, profile, maxEncodedBytes)
	if !reuse {
		return BundleEncoding{}, false, nil
	}
	if preferred == wire.AlgoNone {
		s.observeBundle(key, profile, wire.AlgoNone, true, 0, maxEncodedBytes)
		return BundleEncoding{}, true, nil
	}
	payload, err := encodeBundleInt24(channels, ids, sampleRate, preferred)
	if err != nil || len(payload) == 0 {
		return BundleEncoding{}, false, nil
	}
	encodedBytes := len(payload) + len(ids)*flac.BundleChannelDescSize
	if encodedBytes >= maxEncodedBytes || (s.policy == BestPolicyBalanced && !worthwhileUpgrade(maxEncodedBytes, encodedBytes)) {
		return BundleEncoding{}, false, nil
	}
	s.observeBundle(key, profile, preferred, true, encodedBytes, maxEncodedBytes)
	return BundleEncoding{Payload: payload, Algo: preferred, Used: true}, true, nil
}

// ExploreBundleInt16 compares every eligible bundle codec with a previously
// encoded separate-channel budget and records the winner.
func (s *AdaptiveSelector) ExploreBundleInt16(ids []uint16, channels [][]int16, sampleRate float64, maxEncodedBytes int) (BundleEncoding, error) {
	if len(channels) == 0 || len(ids) != len(channels) {
		return BundleEncoding{}, nil
	}
	key := bundleKey(wire.DataTypeADC_RAW_INT16, ids, len(channels[0]), sampleRate)
	profile := profileBundle(channels)
	result, err := encodeBestBundleInt16WithPolicy(channels, ids, sampleRate, block.BlockCodecBest, wire.AlgoNone, false, maxEncodedBytes, s.policy)
	if err == nil {
		encodedBytes := 0
		if result.Used {
			encodedBytes = len(result.Payload) + len(ids)*flac.BundleChannelDescSize
		}
		s.observeBundle(key, profile, result.Algo, false, encodedBytes, maxEncodedBytes)
	}
	return result, err
}

// ExploreBundleInt32 is the INT24-host equivalent.
func (s *AdaptiveSelector) ExploreBundleInt32(ids []uint16, channels [][]int32, sampleRate float64, maxEncodedBytes int) (BundleEncoding, error) {
	if len(channels) == 0 || len(ids) != len(channels) {
		return BundleEncoding{}, nil
	}
	key := bundleKey(wire.DataTypeADC_RAW_INT24, ids, len(channels[0]), sampleRate)
	profile := profileBundle(channels)
	result, err := encodeBestBundleInt24WithPolicy(channels, ids, sampleRate, block.BlockCodecBest, wire.AlgoNone, false, maxEncodedBytes, s.policy)
	if err == nil {
		encodedBytes := 0
		if result.Used {
			encodedBytes = len(result.Payload) + len(ids)*flac.BundleChannelDescSize
		}
		s.observeBundle(key, profile, result.Algo, false, encodedBytes, maxEncodedBytes)
	}
	return result, err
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

func profileValues[T ~int16 | ~int32](samples []T) signalProfile {
	if len(samples) < 2 {
		return signalProfile{}
	}
	step := (len(samples) - 1) / 1024
	if step < 1 {
		step = 1
	}
	minValue, maxValue, previous := int64(samples[0]), int64(samples[0]), int64(samples[0])
	var maxDelta, zero, count, firstAbs, secondAbs uint64
	var previousDelta int64
	for i := step; i < len(samples); i += step {
		value := int64(samples[i])
		if value < minValue {
			minValue = value
		}
		if value > maxValue {
			maxValue = value
		}
		delta := value - previous
		absolute := abs64(delta)
		if absolute == 0 {
			zero++
		}
		if absolute > maxDelta {
			maxDelta = absolute
		}
		firstAbs += absolute
		if count > 0 {
			secondAbs += abs64(delta - previousDelta)
		}
		previous, previousDelta = value, delta
		count++
	}
	return signalProfile{rangeBits: uint8(bits.Len64(uint64(maxValue - minValue))), deltaBits: uint8(bits.Len64(maxDelta)), zeroPermille: uint16(1000 * zero / max64(count, 1)), secondRatioPermille: uint16(min64(65535, 1000*secondAbs/max64(firstAbs, 1)))}
}

func profileBundle[T ~int16 | ~int32](channels [][]T) signalProfile {
	if len(channels) == 0 {
		return signalProfile{}
	}
	profile := profileValues(channels[0])
	limit := len(channels)
	if limit > 8 {
		limit = 8
	}
	var residual, baseline uint64
	for ch := 1; ch < limit; ch++ {
		if len(channels[ch]) != len(channels[ch-1]) || len(channels[ch]) < 2 {
			continue
		}
		step := (len(channels[ch]) - 1) / 256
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
	return absInt(int(a.rangeBits)-int(b.rangeBits)) > 2 || absInt(int(a.deltaBits)-int(b.deltaBits)) > 2 || absInt(int(a.zeroPermille)-int(b.zeroPermille)) > 180 || absInt(int(a.secondRatioPermille)-int(b.secondRatioPermille)) > 300 || absInt(int(a.crossPermille)-int(b.crossPermille)) > 180
}
func blendProfile(a, b signalProfile) signalProfile {
	return signalProfile{uint8((uint16(a.rangeBits)*3 + uint16(b.rangeBits)) / 4), uint8((uint16(a.deltaBits)*3 + uint16(b.deltaBits)) / 4), uint16((uint32(a.zeroPermille)*3 + uint32(b.zeroPermille)) / 4), uint16((uint32(a.secondRatioPermille)*3 + uint32(b.secondRatioPermille)) / 4), uint16((uint32(a.crossPermille)*3 + uint32(b.crossPermille)) / 4)}
}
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
