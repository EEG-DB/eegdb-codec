package strategy

import (
	"errors"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/format/flac"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestBundlePlanEncodesOnlyEstimatedWinner(t *testing.T) {
	calls := make(map[wire.Algo]int)
	estimates := []payloadEstimate{
		{algo: wire.AlgoNone, bytes: 2000},
		{algo: wire.AlgoMultiChannelRice, bytes: 900},
		{algo: wire.AlgoGraphRice, bytes: 1000},
	}
	result, err := chooseBundle(block.BlockCodecSmallest, wire.AlgoNone, 4, 2000, SelectionSmallest, estimates, func(algo wire.Algo) ([]byte, error) {
		calls[algo]++
		return make([]byte, 920), nil
	})

	require.NoError(t, err)
	require.True(t, result.Used)
	require.Equal(t, wire.AlgoMultiChannelRice, result.Algo)
	require.Equal(t, 1, calls[wire.AlgoMultiChannelRice])
	require.Zero(t, calls[wire.AlgoGraphRice])
}

func TestBundlePlanTriesChallengerOnSelectedEncoderFailure(t *testing.T) {
	calls := make(map[wire.Algo]int)
	estimates := []payloadEstimate{
		{algo: wire.AlgoNone, bytes: 2000},
		{algo: wire.AlgoMultiChannelRice, bytes: 900},
		{algo: wire.AlgoGraphRice, bytes: 1000},
	}
	result, err := chooseBundle(block.BlockCodecSmallest, wire.AlgoNone, 4, 2000, SelectionSmallest, estimates, func(algo wire.Algo) ([]byte, error) {
		calls[algo]++
		if algo == wire.AlgoMultiChannelRice {
			return nil, errors.New("encode failed")
		}
		return make([]byte, 950), nil
	})

	require.NoError(t, err)
	require.True(t, result.Used)
	require.Equal(t, wire.AlgoGraphRice, result.Algo)
	require.Equal(t, 1, calls[wire.AlgoMultiChannelRice])
	require.Equal(t, 1, calls[wire.AlgoGraphRice])
}

func TestBundlePlanValidatesChallengerAfterLargeEstimateError(t *testing.T) {
	calls := make(map[wire.Algo]int)
	estimates := []payloadEstimate{
		{algo: wire.AlgoNone, bytes: 2000},
		{algo: wire.AlgoMultiChannelRice, bytes: 900},
		{algo: wire.AlgoGraphRice, bytes: 1000},
	}
	result, err := chooseBundle(block.BlockCodecSmallest, wire.AlgoNone, 4, 2000, SelectionSmallest, estimates, func(algo wire.Algo) ([]byte, error) {
		calls[algo]++
		if algo == wire.AlgoMultiChannelRice {
			return make([]byte, 1800), nil
		}
		return make([]byte, 950), nil
	})

	require.NoError(t, err)
	require.True(t, result.Used)
	require.Equal(t, wire.AlgoGraphRice, result.Algo)
	require.Equal(t, 1, calls[wire.AlgoMultiChannelRice])
	require.Equal(t, 1, calls[wire.AlgoGraphRice])
}

func TestBundlePlanReturnsErrorWhenEveryBundleEncoderFails(t *testing.T) {
	estimates := []payloadEstimate{
		{algo: wire.AlgoNone, bytes: 2000},
		{algo: wire.AlgoMultiChannelRice, bytes: 900},
	}
	result, err := chooseBundle(block.BlockCodecSmallest, wire.AlgoNone, 4, 2000, SelectionSmallest, estimates, func(wire.Algo) ([]byte, error) {
		return nil, errors.New("encode failed")
	})

	require.ErrorContains(t, err, "encode failed")
	require.False(t, result.Used)
}

func TestBundleEstimateTracksCorrelatedEncodingLayouts(t *testing.T) {
	ids, channels := correlatedInt16Bundle(4, 4096)
	profile := profileBundle(channels)
	estimates := estimateBundleCandidates(profile, len(channels), len(channels[0]), 1_000_000, 512, true)
	ranked := rankPayloadEstimates(estimates, SelectionSmallest, wire.AlgoNone)
	require.NotEqual(t, wire.AlgoNone, ranked[0].algo)

	bestActual := int(^uint(0) >> 1)
	selectedActual := 0
	for _, estimate := range estimates {
		if estimate.algo == wire.AlgoNone {
			continue
		}
		payload, err := encodeBundleInt16(channels, ids, 512, estimate.algo)
		require.NoError(t, err)
		actual := len(payload) + len(channels)*flac.BundleChannelDescSize
		if actual < bestActual {
			bestActual = actual
		}
		if estimate.algo == ranked[0].algo {
			selectedActual = actual
		}
	}
	require.Positive(t, selectedActual)
	require.LessOrEqual(t, selectedActual*100, bestActual*125)
}
