package codec

import (
	"github.com/eegdb/eegdb-codec/internal/codec/strategy"
	"github.com/eegdb/eegdb-codec/pkg/wire"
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
	Payload []byte
	Algo    wire.Algo
	Reused  bool
}

func (s *AdaptiveSelector) EncodeInt16(key uint64, values []int16, rate float64) (AdaptiveEncoding, error) {
	result, err := s.inner.EncodeInt16(key, values, rate)
	return AdaptiveEncoding{Payload: result.Payload, Algo: result.Algo, Reused: result.Reused}, err
}

func (s *AdaptiveSelector) EncodeInt24(key uint64, values []int32, rate float64) (AdaptiveEncoding, error) {
	result, err := s.inner.EncodeInt32(key, values, rate)
	return AdaptiveEncoding{Payload: result.Payload, Algo: result.Algo, Reused: result.Reused}, err
}

func (s *AdaptiveSelector) TryCachedBundleInt16(ids []uint16, values [][]int16, rate float64, maxEncodedBytes int) (BundleEncoding, bool, error) {
	result, decided, err := s.inner.TryCachedBundleInt16(ids, values, rate, maxEncodedBytes)
	return publicBundleEncoding(result), decided, err
}

func (s *AdaptiveSelector) TryCachedBundleInt24(ids []uint16, values [][]int32, rate float64, maxEncodedBytes int) (BundleEncoding, bool, error) {
	result, decided, err := s.inner.TryCachedBundleInt32(ids, values, rate, maxEncodedBytes)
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
