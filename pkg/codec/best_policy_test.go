package codec

import (
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestParseBestPolicy(t *testing.T) {
	policy, err := ParseBestPolicy("balanced")
	require.NoError(t, err)
	require.Equal(t, BestPolicyBalanced, policy)
	require.Equal(t, "balanced", policy.String())
	_, err = ParseBestPolicy("unknown")
	require.Error(t, err)
}

func TestBalancedSelectorRoundTrip(t *testing.T) {
	values := benchmarkEEGInt16()
	selector := NewBestSelectorWithOptions(wire.DefaultSegmentDurationSec, BestSelectorOptions{Policy: BestPolicyBalanced, MaxCandidateConcurrency: 2})
	encoded, err := selector.EncodeInt16(1, values, 512)
	require.NoError(t, err)
	decoded, err := DecodeInt16Samples(encoded.Payload, encoded.Algo, len(values))
	require.NoError(t, err)
	require.Equal(t, values, decoded)
}
