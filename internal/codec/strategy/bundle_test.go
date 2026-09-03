package strategy

import (
	"errors"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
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
	result, err := chooseBundle(block.BlockCodecBest, wire.AlgoNone, 4, 2000, BestPolicySmallest, estimates, func(algo wire.Algo) ([]byte, error) {
		calls[algo]++
		return make([]byte, 920), nil
	})

	require.NoError(t, err)
	require.True(t, result.Used)
	require.Equal(t, wire.AlgoMultiChannelRice, result.Algo)
	require.Equal(t, 1, calls[wire.AlgoMultiChannelRice])
	require.Zero(t, calls[wire.AlgoGraphRice])
}

func TestBundlePlanFallsBackToSeparateOnSelectedEncoderFailure(t *testing.T) {
	calls := make(map[wire.Algo]int)
	estimates := []payloadEstimate{
		{algo: wire.AlgoNone, bytes: 2000},
		{algo: wire.AlgoMultiChannelRice, bytes: 900},
		{algo: wire.AlgoGraphRice, bytes: 1000},
	}
	result, err := chooseBundle(block.BlockCodecBest, wire.AlgoNone, 4, 2000, BestPolicySmallest, estimates, func(algo wire.Algo) ([]byte, error) {
		calls[algo]++
		return nil, errors.New("encode failed")
	})

	require.NoError(t, err)
	require.False(t, result.Used)
	require.Equal(t, 1, calls[wire.AlgoMultiChannelRice])
	require.Zero(t, calls[wire.AlgoGraphRice])
}
