package strategy

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/raw"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestRawCacheReturnsOriginalBuffer(t *testing.T) {
	v16, v24 := []int16{-8, 100, 1000}, []int32{-8388608, 8388607, 0}
	p16 := raw.EncodeInt16(v16)
	p24, err := raw.EncodeInt24(v24)
	require.NoError(t, err)
	x, _ := enforceInt16Baselines(v16, 256, 1, p16, wire.AlgoNone)
	y, _ := enforceInt32Baselines(v24, 256, 1, p24, wire.AlgoNone)
	require.Same(t, &x[0], &p16[0])
	require.Same(t, &y[0], &p24[0])
}

func TestDiscreteCacheReplansDenseWaveform(t *testing.T) {
	s := NewAdaptiveSelector(1, block.BlockCodecBalanced)
	x := make([]int16, 2048)
	y := make([]int32, len(x))
	for i := range x {
		x[i] = int16(i)
		y[i] = int32(i)
	}
	// Isolate dictionary overflow from the profile drift checks.
	s.chunks[chunkKey(1, wire.DataTypeADC_RAW_INT16, len(x), 256)] = adaptiveChoice{algo: wire.AlgoColumnar, profile: profileValuesForMode(x, 256, 2, s.mode)}
	s.chunks[chunkKey(2, wire.DataTypeADC_RAW_INT24, len(y), 256)] = adaptiveChoice{algo: wire.AlgoColumnar, profile: profileValuesForMode(y, 256, 3, s.mode)}
	a, err := s.EncodeInt16(1, x, 256)
	require.NoError(t, err)
	b, err := s.EncodeInt32(2, y, 256)
	require.NoError(t, err)
	for _, result := range []AdaptiveEncoding{a, b} {
		require.True(t, result.Explored)
		require.False(t, result.Reused)
		require.NotEqual(t, wire.AlgoNone, result.Algo)
		require.NotEqual(t, wire.AlgoColumnar, result.Algo)
	}
}

func TestWeakDeltaDoesNotDisplaceRiceChallenger(t *testing.T) {
	calls := map[wire.Algo]int{}
	plans := []estimatedPCMPlan{
		{payloadEstimate: payloadEstimate{algo: wire.AlgoNone, bytes: 2000}, encode: countingEncoder(calls, wire.AlgoNone, 2000)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoLPCRice, bytes: 900}, encode: countingEncoder(calls, wire.AlgoLPCRice, 1050)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoPredictiveRice, bytes: 1010}, encode: countingEncoder(calls, wire.AlgoPredictiveRice, 940)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoDeltaBitPack, bytes: 1200}, weakWrap: true, encode: countingEncoder(calls, wire.AlgoDeltaBitPack, 1250)},
	}
	r, err := encodeEstimatedPCMPlans(plans, SelectionSmallest, wire.AlgoNone)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoPredictiveRice, r.algo)
	require.Zero(t, calls[wire.AlgoDeltaBitPack])
}

func TestSignedDeltaWidthProfile(t *testing.T) {
	x := []int16{0, -8, -1, -9, -2}
	p := profileValues(x, len(x))
	require.Equal(t, uint8(4), p.segmentDeltaMeanBits)
	require.Equal(t, 5, estimateDeltaSignalPayload(p, len(x), len(x), 2))
}
