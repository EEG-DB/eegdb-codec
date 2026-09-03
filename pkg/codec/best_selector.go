package codec

import (
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/strategy"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// BestSelector caches Best winners for stable streams. It is not safe for
// concurrent use; a storage writer should own one selector instance.
type BestSelector struct{ inner *strategy.AdaptiveSelector }

type BestPolicy uint8

const (
	BestPolicySmallest BestPolicy = iota
	BestPolicyBalanced
)

func ParseBestPolicy(value string) (BestPolicy, error) {
	switch value {
	case "", "smallest":
		return BestPolicySmallest, nil
	case "balanced":
		return BestPolicyBalanced, nil
	default:
		return BestPolicySmallest, fmt.Errorf("unknown best policy %q (want smallest|balanced)", value)
	}
}

func (p BestPolicy) String() string {
	if p == BestPolicyBalanced {
		return "balanced"
	}
	return "smallest"
}

type BestSelectorOptions struct {
	Policy BestPolicy
	// MaxCandidateConcurrency is retained for source compatibility. Best now
	// encodes one estimated winner, so candidate concurrency is not used.
	MaxCandidateConcurrency int
}

func NewBestSelector(segmentDurationSec float64) *BestSelector {
	return NewBestSelectorWithOptions(segmentDurationSec, BestSelectorOptions{Policy: BestPolicySmallest})
}

func NewBestSelectorWithOptions(segmentDurationSec float64, options BestSelectorOptions) *BestSelector {
	policy := strategy.BestPolicySmallest
	if options.Policy == BestPolicyBalanced {
		policy = strategy.BestPolicyBalanced
	}
	return &BestSelector{inner: strategy.NewAdaptiveSelectorWithOptions(segmentDurationSec, policy, options.MaxCandidateConcurrency)}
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
