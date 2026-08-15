package codec

import (
	"github.com/eegdb/eegdb-codec/internal/codec/strategy"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// BestSelector caches Best winners for stable streams. It is not safe for
// concurrent use; a storage writer should own one selector instance.
type BestSelector struct{ inner *strategy.AdaptiveSelector }

func NewBestSelector() *BestSelector { return &BestSelector{inner: strategy.NewAdaptiveSelector()} }
func (s *BestSelector) PreferredInt16(key uint64, values []int16) (uint8, bool) {
	a, ok := s.inner.PreferredInt16(key, values)
	return uint8(a), ok
}
func (s *BestSelector) PreferredInt32(key uint64, values []int32) (uint8, bool) {
	a, ok := s.inner.PreferredInt32(key, values)
	return uint8(a), ok
}
func (s *BestSelector) ObserveInt16(key uint64, values []int16, algo uint8, reused bool) {
	s.inner.ObserveInt16(key, values, wire.Algo(algo), reused)
}
func (s *BestSelector) ObserveInt32(key uint64, values []int32, algo uint8, reused bool) {
	s.inner.ObserveInt32(key, values, wire.Algo(algo), reused)
}
func (s *BestSelector) PreferredBundleInt16(ids []uint16, values [][]int16, rate float64) (uint8, bool) {
	a, ok := s.inner.PreferredBundleInt16(ids, values, rate)
	return uint8(a), ok
}
func (s *BestSelector) PreferredBundleInt24(ids []uint16, values [][]int32, rate float64) (uint8, bool) {
	a, ok := s.inner.PreferredBundleInt32(ids, values, rate)
	return uint8(a), ok
}
func (s *BestSelector) ObserveBundleInt16(ids []uint16, values [][]int16, rate float64, algo uint8, reused bool) {
	s.inner.ObserveBundleInt16(ids, values, rate, wire.Algo(algo), reused)
}
func (s *BestSelector) ObserveBundleInt24(ids []uint16, values [][]int32, rate float64, algo uint8, reused bool) {
	s.inner.ObserveBundleInt32(ids, values, rate, wire.Algo(algo), reused)
}
