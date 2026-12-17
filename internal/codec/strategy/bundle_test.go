package strategy

import (
	"encoding/binary"
	"errors"
	"math/rand"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/flac"
	"github.com/EEG-DB/eegdb-codec/internal/codec/multichannel"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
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
		payload, err := encodeBundleInt16(channels, ids, 512, estimate.algo, graphSearchForMode(SelectionBalanced))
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

func TestGraphTrialBudget(t *testing.T) {
	for _, tc := range []struct {
		mode      SelectionMode
		estimate  int
		wantTrial bool
	}{
		{SelectionBalanced, 9400, false},
		{SelectionBalanced, 9044, true},
		{SelectionBalanced, 9045, false},
		{SelectionBalanced, 8000, true},
		{SelectionSmallest, 9400, true},
	} {
		calls := 0
		estimates := []payloadEstimate{{algo: wire.AlgoNone, bytes: 10000}, {algo: wire.AlgoGraphRice, bytes: tc.estimate}}
		got, err := chooseBundle(adaptiveBlockCodec(tc.mode), wire.AlgoNone, 4, 10000, tc.mode, estimates, func(algo wire.Algo) ([]byte, error) {
			calls++
			return make([]byte, tc.estimate-4*flac.BundleChannelDescSize), nil
		})
		require.NoError(t, err)
		require.Equal(t, tc.wantTrial, calls > 0)
		require.Equal(t, tc.wantTrial, got.Used)
	}
}

func TestBundleCostsTrackNegativeGain(t *testing.T) {
	ids := []uint16{0, 1}
	channels := [][]int16{make([]int16, 4096), make([]int16, 4096)}
	state := uint32(1)
	for i := range channels[0] {
		state = 1664525*state + 1013904223
		channels[0][i] = int16(state>>18) - 8192
		channels[1][i] = -2 * channels[0][i]
	}
	profiles := []SignalProfile{profileValues(channels[0], 512), profileValues(channels[1], 512)}
	mc, graph := AuditBundleCosts(channels, profiles, 512)
	require.Less(t, graph, mc)
	for algo, estimate := range map[wire.Algo]int{wire.AlgoGraphRice: graph, wire.AlgoMultiChannelRice: mc} {
		payload, err := encodeBundleInt16(channels, ids, 512, algo, graphSearchForMode(SelectionBalanced))
		require.NoError(t, err)
		actual := len(payload) + len(ids)*flac.BundleChannelDescSize
		require.InEpsilon(t, actual, estimate, 0.05, algo)
	}
}

func TestSmallestGraphExplorationAndReuse(t *testing.T) {
	ids, x := correlatedInt16Bundle(12, 2400)
	for ch := range x {
		if ch%2 != 0 {
			for i, v := range x[ch] {
				x[ch][i] = -v
			}
		}
	}
	const budget = 12 * 2400 * 2
	s := NewAdaptiveSelector(1, block.BlockCodecSmallest)
	first, err := s.ExploreBundleInt16(ids, x, 160, budget)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoGraphRice, first.Algo)
	require.EqualValues(t, 3, binary.LittleEndian.Uint16(first.Payload[6:]))
	cached, decided, err := s.TryCachedBundleInt16(ids, x, 160, budget)
	require.NoError(t, err)
	require.True(t, decided)
	require.Equal(t, first, cached)
	require.Equal(t, 256, graphSearchForMode(SelectionBalanced).FrameSamples(160))
	require.Equal(t, 2048, graphSearchForMode(SelectionSmallest).FrameSamples(4096))
}

func TestArchiveInt24JointGraphAndReuse(t *testing.T) {
	const n = 1480
	ids := []uint16{1, 2, 3}
	x := [][]int32{make([]int32, n), make([]int32, n), make([]int32, n)}
	rng := rand.New(rand.NewSource(170))
	for i := range n {
		x[0][i], x[1][i] = rng.Int31n(6000001)-3000000, rng.Int31n(6000001)-3000000
		x[2][i] = x[0][i] - x[1][i] + 1000000
	}
	const budget = 3 * 3 * n
	s := NewAdaptiveSelector(1, block.BlockCodecSmallest)
	first, err := s.ExploreBundleInt32(ids, x, 256, budget)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoGraphRice, first.Algo)
	expected, err := multichannel.EncodeGraphRiceInt24WithSearch(x, ids, 256, multichannel.ArchiveGraph)
	require.NoError(t, err)
	require.Equal(t, expected, first.Payload)
	got, err := multichannel.DecodeGraphRiceInt24Channel(first.Payload, 2, 1001, 1402)
	require.NoError(t, err)
	require.Equal(t, x[2][1001:1402], got)
	cached, decided, err := s.TryCachedBundleInt32(ids, x, 256, budget)
	require.NoError(t, err)
	require.True(t, decided)
	require.Equal(t, first, cached)
}

func TestArchiveSavingsDoNotPruneGraphTrialOrExceedBudget(t *testing.T) {
	ids, channels := correlatedInt16Bundle(12, 2400)
	profiles := make([]SignalProfile, len(channels))
	for i, x := range channels {
		profiles[i] = profileValues(x, 160)
		profiles[i].archiveSavings = 1200
	}
	selector := NewAdaptiveSelector(1, block.BlockCodecSmallest)
	const budget = 1000
	got, err := selector.SelectBundleInt16WithProfiles(ids, channels, profiles, 160, budget, true)
	require.NoError(t, err)
	require.False(t, got.Used)
	key := bundleKey(wire.DataTypeADC_RAW_INT16, ids, 2400, 160)
	prior := selector.bundles[key]
	require.Equal(t, budget+len(channels)*1200, prior.lastReferenceBytes)
	require.NotEqual(t, wire.AlgoNone, prior.algo)
	require.Greater(t, prior.lastEncodedBytes, budget)
}

func TestMultiChannelFLACRequiresExplicitPolicy(t *testing.T) {
	// Only the independent-subframe FLAC estimate fits this budget.
	profile := SignalProfile{bundleIndependentRiceBitsPermille: 1200, bundleReferenceRiceBitsPermille: 24000, bundleGraphRiceBitsPermille: 24000}
	channels := [][]int16{make([]int16, 4096), make([]int16, 4096)}
	ids := []uint16{0, 1}
	for _, policy := range []block.BlockCodec{block.BlockCodecBalanced, block.BlockCodecSmallest, block.BlockCodecFLAC} {
		result, err := encodeAdaptiveBundleInt16WithProfile(channels, ids, 256, policy, wire.AlgoNone, 8000, selectionMode(policy), profile)
		require.NoError(t, err)
		if policy == block.BlockCodecFLAC {
			require.True(t, result.Used)
			require.Equal(t, wire.AlgoMultiChannelFLAC, result.Algo)
		} else {
			require.False(t, result.Used)
		}
	}
}
