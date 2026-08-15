package codec

import (
	"github.com/eegdb/eegdb-codec/internal/codec/strategy"
)

// BestSelector caches Best winners for stable streams. It is not safe for
// concurrent use; a storage writer should own one selector instance.
type BestSelector struct{ inner *strategy.AdaptiveSelector }

func NewBestSelector() *BestSelector { return &BestSelector{inner: strategy.NewAdaptiveSelector()} }

type AdaptiveEncoding struct {
	Payload []byte
	Algo    uint8
	Reused  bool
}

func (s *BestSelector) EncodeInt16(key uint64, values []int16, rate float64) (AdaptiveEncoding, error) {
	result, err := s.inner.EncodeInt16(key, values, rate)
	return AdaptiveEncoding{Payload: result.Payload, Algo: uint8(result.Algo), Reused: result.Reused}, err
}

func (s *BestSelector) EncodeInt24(key uint64, values []int32, rate float64) (AdaptiveEncoding, error) {
	result, err := s.inner.EncodeInt32(key, values, rate)
	return AdaptiveEncoding{Payload: result.Payload, Algo: uint8(result.Algo), Reused: result.Reused}, err
}

func (s *BestSelector) EncodeBundleInt16(ids []uint16, values [][]int16, rate float64, policy BlockCodec, maxEncodedBytes int) (BundleEncoding, error) {
	return s.inner.EncodeBundleInt16(ids, values, rate, policy, maxEncodedBytes)
}

func (s *BestSelector) EncodeBundleInt24(ids []uint16, values [][]int32, rate float64, policy BlockCodec, maxEncodedBytes int) (BundleEncoding, error) {
	return s.inner.EncodeBundleInt32(ids, values, rate, policy, maxEncodedBytes)
}
