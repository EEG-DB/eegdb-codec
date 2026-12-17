package codec

import (
	"github.com/EEG-DB/eegdb-codec/internal/codec/strategy"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// AdaptiveSelector caches adaptive winners for stable streams. It is not safe for
// concurrent use; a storage writer should own one selector instance.
type AdaptiveSelector struct{ inner *strategy.AdaptiveSelector }

func NewAdaptiveSelector(segmentDurationSec float64, mode BlockCodec) *AdaptiveSelector {
	if !IsAdaptiveBlockCodec(mode) {
		panic("adaptive selector requires fast, balanced, or smallest mode")
	}
	return &AdaptiveSelector{inner: strategy.NewAdaptiveSelector(segmentDurationSec, internalBlockCodec(mode))}
}

type AdaptiveEncoding struct {
	Payload        []byte
	Algo           wire.Algo
	Reused         bool
	Profile        AdaptiveProfile
	Explored       bool
	PlannedAlgo    wire.Algo
	EstimatedBytes int
	RunnerUpBytes  int
}

// AdaptiveProfile is an opaque feature summary that can be reused by bundle
// selection without rescanning each channel.
type AdaptiveProfile struct{ inner strategy.SignalProfile }

func (s *AdaptiveSelector) EncodeInt16(key uint64, values []int16, rate float64) (AdaptiveEncoding, error) {
	result, err := s.inner.EncodeInt16(key, values, rate)
	return AdaptiveEncoding{Payload: result.Payload, Algo: result.Algo, Reused: result.Reused, Profile: AdaptiveProfile{inner: result.Profile}, Explored: result.Explored, PlannedAlgo: result.PlannedAlgo, EstimatedBytes: result.EstimatedBytes, RunnerUpBytes: result.RunnerUpBytes}, err
}

func (s *AdaptiveSelector) EncodeInt24(key uint64, values []int32, rate float64) (AdaptiveEncoding, error) {
	result, err := s.inner.EncodeInt32(key, values, rate)
	return AdaptiveEncoding{Payload: result.Payload, Algo: result.Algo, Reused: result.Reused, Profile: AdaptiveProfile{inner: result.Profile}, Explored: result.Explored, PlannedAlgo: result.PlannedAlgo, EstimatedBytes: result.EstimatedBytes, RunnerUpBytes: result.RunnerUpBytes}, err
}

func internalProfiles(profiles []AdaptiveProfile) []strategy.SignalProfile {
	result := make([]strategy.SignalProfile, len(profiles))
	for index := range profiles {
		result[index] = profiles[index].inner
	}
	return result
}

func (s *AdaptiveSelector) TryCachedBundleInt16(ids []uint16, values [][]int16, rate float64, maxEncodedBytes int) (BundleEncoding, bool, error) {
	result, decided, err := s.inner.TryCachedBundleInt16(ids, values, rate, maxEncodedBytes)
	return publicBundleEncoding(result), decided, err
}

func (s *AdaptiveSelector) TryCachedBundleInt24(ids []uint16, values [][]int32, rate float64, maxEncodedBytes int) (BundleEncoding, bool, error) {
	result, decided, err := s.inner.TryCachedBundleInt32(ids, values, rate, maxEncodedBytes)
	return publicBundleEncoding(result), decided, err
}

func (s *AdaptiveSelector) TryCachedBundleInt16WithProfiles(ids []uint16, values [][]int16, profiles []AdaptiveProfile, rate float64, maxEncodedBytes int) (BundleEncoding, bool, error) {
	result, decided, err := s.inner.TryCachedBundleInt16WithProfiles(ids, values, internalProfiles(profiles), rate, maxEncodedBytes)
	return publicBundleEncoding(result), decided, err
}

func (s *AdaptiveSelector) TryCachedBundleInt24WithProfiles(ids []uint16, values [][]int32, profiles []AdaptiveProfile, rate float64, maxEncodedBytes int) (BundleEncoding, bool, error) {
	result, decided, err := s.inner.TryCachedBundleInt32WithProfiles(ids, values, internalProfiles(profiles), rate, maxEncodedBytes)
	return publicBundleEncoding(result), decided, err
}

func (s *AdaptiveSelector) ExploreBundleInt16(ids []uint16, values [][]int16, rate float64, maxEncodedBytes int) (BundleEncoding, error) {
	result, err := s.inner.ExploreBundleInt16(ids, values, rate, maxEncodedBytes)
	return publicBundleEncoding(result), err
}

func (s *AdaptiveSelector) ExploreBundleInt24(ids []uint16, values [][]int32, rate float64, maxEncodedBytes int) (BundleEncoding, error) {
	result, err := s.inner.ExploreBundleInt32(ids, values, rate, maxEncodedBytes)
	return publicBundleEncoding(result), err
}

func (s *AdaptiveSelector) ExploreBundleInt16WithProfiles(ids []uint16, values [][]int16, profiles []AdaptiveProfile, rate float64, maxEncodedBytes int) (BundleEncoding, error) {
	result, err := s.inner.ExploreBundleInt16WithProfiles(ids, values, internalProfiles(profiles), rate, maxEncodedBytes)
	return publicBundleEncoding(result), err
}

func (s *AdaptiveSelector) ExploreBundleInt24WithProfiles(ids []uint16, values [][]int32, profiles []AdaptiveProfile, rate float64, maxEncodedBytes int) (BundleEncoding, error) {
	result, err := s.inner.ExploreBundleInt32WithProfiles(ids, values, internalProfiles(profiles), rate, maxEncodedBytes)
	return publicBundleEncoding(result), err
}

// Clone starts a speculative encoding from the same history. Encoding on
// the copy does not train the original selector.
func (s *AdaptiveSelector) Clone() *AdaptiveSelector {
	return &AdaptiveSelector{inner: s.inner.Clone()}
}

// SelectBundleInt16WithProfiles tries reuse then explores using the same joint
// statistics. Set audit to force exploration even on a stable cache hit.
func (s *AdaptiveSelector) SelectBundleInt16WithProfiles(ids []uint16, values [][]int16, profiles []AdaptiveProfile, rate float64, budget int, audit bool) (BundleEncoding, error) {
	result, err := s.inner.SelectBundleInt16WithProfiles(ids, values, internalProfiles(profiles), rate, budget, audit)
	return publicBundleEncoding(result), err
}

// SelectBundleInt24WithProfiles tries reuse then explores using the same joint
// statistics. Set audit to force exploration even on a stable cache hit.
func (s *AdaptiveSelector) SelectBundleInt24WithProfiles(ids []uint16, values [][]int32, profiles []AdaptiveProfile, rate float64, budget int, audit bool) (BundleEncoding, error) {
	result, err := s.inner.SelectBundleInt32WithProfiles(ids, values, internalProfiles(profiles), rate, budget, audit)
	return publicBundleEncoding(result), err
}
