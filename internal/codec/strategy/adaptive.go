package strategy

import (
	"math"
	"math/bits"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/format/flac"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// Profile drift already triggers an immediate re-evaluation. Stable streams can
// therefore audit less frequently without paying all Best candidates each minute.
const bestExploreInterval = 256
const negativeBundleExploreInterval = 16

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
	chunks             map[uint64]adaptiveChoice
	bundles            map[bundleChoiceKey]adaptiveChoice
	segmentDurationSec float64
}

// AdaptiveEncoding is one atomic selector decision and encoding result.
type AdaptiveEncoding struct {
	Payload []byte
	Algo    wire.Algo
	Reused  bool
}

func NewAdaptiveSelector(segmentDurationSec float64) *AdaptiveSelector {
	return &AdaptiveSelector{chunks: make(map[uint64]adaptiveChoice), bundles: make(map[bundleChoiceKey]adaptiveChoice), segmentDurationSec: segmentDurationSec}
}

func (s *AdaptiveSelector) preferredChunk(key uint64, profile signalProfile) (wire.Algo, bool) {
	choice, ok := s.chunks[key]
	if !ok || choice.uses%bestExploreInterval == 0 || profileDrifted(choice.profile, profile) {
		return wire.AlgoNone, false
	}
	return choice.algo, true
}

func (s *AdaptiveSelector) observeChunk(key uint64, profile signalProfile, algo wire.Algo, reused bool) {
	choice := s.chunks[key]
	choice.uses++
	if !reused || choice.algo != algo {
		choice.algo, choice.profile = algo, profile
	} else {
		choice.profile = blendProfile(choice.profile, profile)
	}
	s.chunks[key] = choice
}

// EncodeInt16 selects, encodes, and records a winner as one operation.
func (s *AdaptiveSelector) EncodeInt16(streamKey uint64, samples []int16, sampleRate float64) (AdaptiveEncoding, error) {
	profile := profileValues(samples)
	preferred, reuse := s.preferredChunk(streamKey, profile)
	payload, algo, reused, err := encodeAdaptivePCM16(samples, sampleRate, s.segmentDurationSec, preferred, reuse)
	if err != nil {
		return AdaptiveEncoding{}, err
	}
	s.observeChunk(streamKey, profile, algo, reused)
	return AdaptiveEncoding{Payload: payload, Algo: algo, Reused: reused}, nil
}

// EncodeInt32 is the INT24-host equivalent of EncodeInt16.
func (s *AdaptiveSelector) EncodeInt32(streamKey uint64, samples []int32, sampleRate float64) (AdaptiveEncoding, error) {
	profile := profileValues(samples)
	preferred, reuse := s.preferredChunk(streamKey, profile)
	payload, algo, reused, err := encodeAdaptivePCM32(samples, sampleRate, s.segmentDurationSec, preferred, reuse)
	if err != nil {
		return AdaptiveEncoding{}, err
	}
	s.observeChunk(streamKey, profile, algo, reused)
	return AdaptiveEncoding{Payload: payload, Algo: algo, Reused: reused}, nil
}

func encodeAdaptivePCM16(samples []int16, sampleRate, segmentDurationSec float64, preferred wire.Algo, reuse bool) ([]byte, wire.Algo, bool, error) {
	if reuse {
		if payload, algo, err := EncodeInt16Preferred(samples, preferred, sampleRate, segmentDurationSec); err == nil {
			return payload, algo, true, nil
		}
	}
	payload, algo, err := EncodeInt16(samples, block.BlockCodecBest, sampleRate, segmentDurationSec)
	return payload, algo, false, err
}

func encodeAdaptivePCM32(samples []int32, sampleRate, segmentDurationSec float64, preferred wire.Algo, reuse bool) ([]byte, wire.Algo, bool, error) {
	if reuse {
		if payload, algo, err := EncodeInt32Preferred(samples, preferred, sampleRate, segmentDurationSec); err == nil {
			return payload, algo, true, nil
		}
	}
	payload, algo, err := EncodeInt32(samples, block.BlockCodecBest, sampleRate, segmentDurationSec)
	return payload, algo, false, err
}

func (s *AdaptiveSelector) preferredBundle(key bundleChoiceKey, profile signalProfile, maxEncodedBytes int) (wire.Algo, bool) {
	choice, ok := s.bundles[key]
	if !ok || choice.uses%bestExploreInterval == 0 || profileDrifted(choice.profile, profile) {
		return wire.AlgoNone, false
	}
	if choice.algo == wire.AlgoNone && (choice.uses%negativeBundleExploreInterval == 0 || referenceBudgetDrifted(choice.lastReferenceBytes, maxEncodedBytes)) {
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
	if encodedBytes >= maxEncodedBytes {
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
	if encodedBytes >= maxEncodedBytes {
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
	result, err := EncodeBestBundleInt16(channels, ids, sampleRate, block.BlockCodecBest, wire.AlgoNone, false, maxEncodedBytes)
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
	result, err := EncodeBestBundleInt24(channels, ids, sampleRate, block.BlockCodecBest, wire.AlgoNone, false, maxEncodedBytes)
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
