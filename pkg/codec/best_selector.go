package codec

import (
	"github.com/eegdb/eegdb-codec/internal/codec/strategy"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// BestSelector caches Best winners for stable streams. It is not safe for
// concurrent use; a storage writer should own one selector instance.
type BestSelector struct{ inner *strategy.AdaptiveSelector }

func NewBestSelector(segmentDurationSec float64) *BestSelector {
	return &BestSelector{inner: strategy.NewAdaptiveSelector(segmentDurationSec)}
}

type AdaptiveEncoding struct {
	Payload []byte
	Algo    wire.Algo
	Reused  bool
}

func (s *BestSelector) EncodeInt16(key uint64, values []int16, rate float64) (AdaptiveEncoding, error) {
	result, err := s.inner.EncodeInt16(key, values, rate)
	return AdaptiveEncoding{Payload: result.Payload, Algo: result.Algo, Reused: result.Reused}, err
}

func (s *BestSelector) EncodeInt24(key uint64, values []int32, rate float64) (AdaptiveEncoding, error) {
	result, err := s.inner.EncodeInt32(key, values, rate)
	return AdaptiveEncoding{Payload: result.Payload, Algo: result.Algo, Reused: result.Reused}, err
}

func (s *BestSelector) TryCachedBundleInt16(ids []uint16, values [][]int16, rate float64, maxEncodedBytes int) (BundleEncoding, bool, error) {
	result, decided, err := s.inner.TryCachedBundleInt16(ids, values, rate, maxEncodedBytes)
	return publicBundleEncoding(result), decided, err
}

func (s *BestSelector) TryCachedBundleInt24(ids []uint16, values [][]int32, rate float64, maxEncodedBytes int) (BundleEncoding, bool, error) {
	result, decided, err := s.inner.TryCachedBundleInt32(ids, values, rate, maxEncodedBytes)
	return publicBundleEncoding(result), decided, err
}

func (s *BestSelector) ExploreBundleInt16(ids []uint16, values [][]int16, rate float64, maxEncodedBytes int) (BundleEncoding, error) {
	result, err := s.inner.ExploreBundleInt16(ids, values, rate, maxEncodedBytes)
	return publicBundleEncoding(result), err
}

func (s *BestSelector) ExploreBundleInt24(ids []uint16, values [][]int32, rate float64, maxEncodedBytes int) (BundleEncoding, error) {
	result, err := s.inner.ExploreBundleInt32(ids, values, rate, maxEncodedBytes)
	return publicBundleEncoding(result), err
}
