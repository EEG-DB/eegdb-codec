package strategy

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/columnar"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestAdaptiveSelectorReusesStableWinnerAndDetectsDrift(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	stable := make([]int16, 2048)
	for i := range stable {
		stable[i] = int16(i / 8)
	}
	first, err := selector.EncodeInt16(3, stable, 1000)
	require.NoError(t, err)
	require.False(t, first.Reused)
	require.True(t, first.Explored)
	require.NotZero(t, first.EstimatedBytes)
	require.NotZero(t, first.RunnerUpBytes)
	key := chunkKey(3, wire.DataTypeADC_RAW_INT16, len(stable), 1000)
	planned := first.Algo
	if planned == wire.AlgoLZ4 || planned == wire.AlgoZstd {
		planned = wire.AlgoDeltaBitPack
	}
	require.NotZero(t, selector.chunks[key].estimateScales[planned])
	second, err := selector.EncodeInt16(3, stable, 1000)
	require.NoError(t, err)
	require.True(t, second.Reused)
	require.False(t, second.Explored)
	require.Zero(t, second.EstimatedBytes)
	require.Equal(t, first.Algo, second.PlannedAlgo)
	require.Equal(t, first.Algo, second.Algo)

	drifted := make([]int16, len(stable))
	for i := range drifted {
		drifted[i] = int16((i*7919)%65535 - 32768)
	}
	driftedResult, err := selector.EncodeInt16(3, drifted, 1000)
	require.NoError(t, err)
	require.False(t, driftedResult.Reused)
	require.True(t, driftedResult.Explored)
}

func TestAdaptiveSelectorReplansWhenCachedAlgorithmIsNotEligible(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	values := []int16{123}
	key := chunkKey(9, wire.DataTypeADC_RAW_INT16, len(values), 256)
	selector.chunks[key] = adaptiveChoice{
		algo:    wire.AlgoLZ4,
		profile: profileValues(values, len(values)),
		uses:    1,
	}

	result, err := selector.EncodeInt16(9, values, 256)
	require.NoError(t, err)
	require.False(t, result.Reused)
	require.NotEqual(t, wire.AlgoLZ4, result.Algo)
	require.Equal(t, wire.Algo(result.Algo), selector.chunks[key].algo)
}

func TestAdaptiveChunkChoiceIncludesShapeAndRate(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	values := make([]int16, 1024)
	for i := range values {
		values[i] = int16(i / 8)
	}
	_, err := selector.EncodeInt16(7, values, 256)
	require.NoError(t, err)

	short, err := selector.EncodeInt16(7, values[:512], 256)
	require.NoError(t, err)
	require.False(t, short.Reused)
	differentRate, err := selector.EncodeInt16(7, values, 512)
	require.NoError(t, err)
	require.False(t, differentRate.Reused)
	require.Len(t, selector.chunks, 3)
}

func TestAdaptiveChunkChoiceCacheIsBounded(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	for i := 1; i <= maxChunkChoices+32; i++ {
		key := chunkKey(uint64(i), wire.DataTypeADC_RAW_INT16, 1, 256)
		selector.observeChunk(key, SignalProfile{}, wire.AlgoNone, wire.AlgoNone, false, 2, 2, 4, EncodingPlan{})
	}
	require.Len(t, selector.chunks, maxChunkChoices)
}

func TestAdaptiveBundleChoiceCacheIsBounded(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	for i := 1; i <= maxBundleChoices+32; i++ {
		key := bundleChoiceKey{dataType: wire.DataTypeADC_RAW_INT16, count: 2, samples: i, channelHash: uint64(i)}
		selector.observeBundle(key, SignalProfile{}, wire.AlgoNone, false, 0, 100)
	}
	require.Len(t, selector.bundles, maxBundleChoices)
}

func TestCachedPCMUsesRawSafetyBaseline(t *testing.T) {
	values := []int16{3, 1, 4, 1}
	payload, algo := enforceInt16Baselines(values, make([]byte, 100), wire.AlgoFLAC)
	require.Equal(t, wire.AlgoNone, algo)
	require.Len(t, payload, len(values)*2)
}

func TestBundleProfileDetectsCrossChannelSimilarity(t *testing.T) {
	base, close, far := make([]int16, 4096), make([]int16, 4096), make([]int16, 4096)
	for i := range base {
		base[i] = int16(i/4 + (i%11)*2)
		close[i] = base[i] + int16(i%3)
		far[i] = int16((i*3571)%65535 - 32768)
	}
	require.Less(t, profileBundle([][]int16{base, close}).crossPermille, profileBundle([][]int16{base, far}).crossPermille)
}

func TestAdaptiveBundleExploresThenReusesWinner(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	ids, channels := correlatedInt16Bundle(4, 4096)

	_, decided, err := selector.TryCachedBundleInt16(ids, channels, 500, int(^uint(0)>>1))
	require.NoError(t, err)
	require.False(t, decided)

	first, err := selector.ExploreBundleInt16(ids, channels, 500, int(^uint(0)>>1))
	require.NoError(t, err)
	require.True(t, first.Used)

	key := bundleKey(wire.DataTypeADC_RAW_INT16, ids, len(channels[0]), 500)
	require.Equal(t, uint32(1), selector.bundles[key].uses)
	require.Equal(t, wire.Algo(first.Algo), selector.bundles[key].algo)

	cached, decided, err := selector.TryCachedBundleInt16(ids, channels, 500, int(^uint(0)>>1))
	require.NoError(t, err)
	require.True(t, decided)
	require.True(t, cached.Used)
	require.Equal(t, first.Algo, cached.Algo)
	require.NotEmpty(t, cached.Payload)
	require.Equal(t, uint32(2), selector.bundles[key].uses)
}

func TestAdaptiveBundleCachesSeparateWinnerWhenSpaceBudgetIsTooSmall(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	ids, channels := correlatedInt16Bundle(4, 1024)

	result, err := selector.ExploreBundleInt16(ids, channels, 250, 1)
	require.NoError(t, err)
	require.False(t, result.Used)

	key := bundleKey(wire.DataTypeADC_RAW_INT16, ids, len(channels[0]), 250)
	require.Equal(t, wire.AlgoNone, selector.bundles[key].algo)

	cached, decided, err := selector.TryCachedBundleInt16(ids, channels, 250, 1)
	require.NoError(t, err)
	require.True(t, decided)
	require.False(t, cached.Used)
	require.Equal(t, uint32(2), selector.bundles[key].uses)
}

func TestAdaptiveBundleReplansCachedWinnerAgainstCurrentBudget(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	ids, channels := correlatedInt16Bundle(4, 2048)
	first, err := selector.ExploreBundleInt16(ids, channels, 500, int(^uint(0)>>1))
	require.NoError(t, err)
	require.True(t, first.Used)

	result, decided, err := selector.TryCachedBundleInt16(ids, channels, 500, len(first.Payload))
	require.NoError(t, err)
	require.True(t, decided)
	require.False(t, result.Used)
}

func TestAdaptiveBundleInvalidatesNegativeCacheWhenBudgetDrifts(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	ids, channels := correlatedInt16Bundle(4, 1024)
	_, err := selector.ExploreBundleInt16(ids, channels, 250, 100)
	require.NoError(t, err)

	_, decided, err := selector.TryCachedBundleInt16(ids, channels, 250, 200)
	require.NoError(t, err)
	require.False(t, decided)
}

func TestAdaptiveBundleReplansFromInvalidCachedCodec(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	ids, channels := correlatedInt16Bundle(3, 2048)
	key := bundleKey(wire.DataTypeADC_RAW_INT16, ids, len(channels[0]), 1000)
	selector.bundles[key] = adaptiveChoice{algo: wire.Algo(255), profile: profileBundle(channels), uses: 1}

	result, decided, err := selector.TryCachedBundleInt16(ids, channels, 1000, int(^uint(0)>>1))
	require.NoError(t, err)
	require.True(t, decided)
	require.True(t, result.Used)
	require.NotEqual(t, wire.Algo(255), selector.bundles[key].algo)
	require.Equal(t, uint32(2), selector.bundles[key].uses)
}

func TestAdaptiveBundleAuditsCachedChoicePeriodically(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	ids, channels := correlatedInt16Bundle(2, 1024)
	key := bundleKey(wire.DataTypeADC_RAW_INT16, ids, len(channels[0]), 200)
	selector.bundles[key] = adaptiveChoice{algo: wire.AlgoMultiChannelRice, profile: profileBundle(channels), uses: 31, nextAudit: 31}

	_, decided, err := selector.TryCachedBundleInt16(ids, channels, 200, int(^uint(0)>>1))
	require.NoError(t, err)
	require.False(t, decided)
	require.Equal(t, uint32(31), selector.bundles[key].uses)
}

func TestAuditIntervalTracksWinnerMargin(t *testing.T) {
	require.Equal(t, uint32(16), auditInterval(990, 1000))
	require.Equal(t, uint32(64), auditInterval(970, 1000))
	require.Equal(t, uint32(256), auditInterval(900, 1000))
	require.Equal(t, uint32(1024), auditInterval(800, 1000))
}

func TestBalancedChunkAuditIntervalIsCappedAndJittered(t *testing.T) {
	balanced := chunkAuditIntervalWithJitter(800, 1000, SelectionBalanced, 7)
	require.GreaterOrEqual(t, balanced, uint32(balancedMaxChunkAuditInterval))
	require.LessOrEqual(t, balanced, uint32(balancedMaxChunkAuditInterval+balancedMaxChunkAuditInterval/8))
	require.Greater(t, chunkAuditIntervalWithJitter(800, 1000, SelectionSmallest, 7), balanced)
	require.Equal(t, auditIntervalWithJitter(970, 1000, 7), chunkAuditIntervalWithJitter(970, 1000, SelectionBalanced, 7))
}

func TestAdaptiveChunkStoresDynamicAuditDeadline(t *testing.T) {
	selector := NewAdaptiveSelector(block.BlockCodecSmallest)
	values := make([]int16, 2048)
	for i := range values {
		values[i] = int16(i / 8)
	}
	_, err := selector.EncodeInt16(44, values, 512)
	require.NoError(t, err)
	key := chunkKey(44, wire.DataTypeADC_RAW_INT16, len(values), 512)
	choice := selector.chunks[key]
	require.Greater(t, choice.nextAudit, choice.uses)
	require.GreaterOrEqual(t, choice.nextAudit-choice.uses, uint32(16))
	require.LessOrEqual(t, choice.nextAudit-choice.uses, uint32(1152))
}

func correlatedInt16Bundle(channelCount, sampleCount int) ([]uint16, [][]int16) {
	ids := make([]uint16, channelCount)
	channels := make([][]int16, channelCount)
	for channel := range channels {
		ids[channel] = uint16(channel)
		channels[channel] = make([]int16, sampleCount)
		for sample := range channels[channel] {
			channels[channel][sample] = int16(600 + sample/6 + (sample%17 - 8) + channel*2 + (sample+channel)%3)
		}
	}
	return ids, channels
}

func TestSelectorTrialIsIndependent(t *testing.T) {
	s := NewAdaptiveSelector(block.BlockCodecBalanced)
	s.chunks[chunkChoiceKey{}] = adaptiveChoice{uses: 3}
	s.bundles[bundleChoiceKey{}] = adaptiveChoice{uses: 4}
	trial := s.Clone()
	require.Equal(t, s, trial)
	clear(trial.chunks)
	clear(trial.bundles)
	trial.clock++
	require.Equal(t, uint32(3), s.chunks[chunkChoiceKey{}].uses)
	require.Equal(t, uint32(4), s.bundles[bundleChoiceKey{}].uses)
	require.Zero(t, s.clock)
}

func TestJointSelectionMatchesSplitCacheAndExploration(t *testing.T) {
	ids, x := correlatedInt16Bundle(5, 1000)
	old, next := NewAdaptiveSelector(block.BlockCodecBalanced), NewAdaptiveSelector(block.BlockCodecBalanced)
	for i, budget := range []int{9000, 9000, 9000, 200, 9000, 9000} {
		audit := i == 2
		if i == 4 {
			for j := range x[2] {
				x[2][j] = int16(j * 739)
			}
		}
		profiles := make([]SignalProfile, len(ids))
		for j := range ids {
			profiles[j] = profileValues(x[j], 500)
		}
		var want BundleEncoding
		var err error
		var decided bool
		if !audit {
			want, decided, err = old.TryCachedBundleInt16WithProfiles(ids, x, profiles, 500, budget)
			require.NoError(t, err)
		}
		if !decided {
			want, err = old.ExploreBundleInt16WithProfiles(ids, x, profiles, 500, budget)
			require.NoError(t, err)
		}
		got, err := next.SelectBundleInt16WithProfiles(ids, x, profiles, 500, budget, audit)
		require.NoError(t, err)
		require.Equal(t, want, got)
		require.Equal(t, old.bundles, next.bundles)
	}
}

func TestRankedHistoryRechecksAndRejectsDrift(t *testing.T) {
	x := make([]int16, 4096)
	for i := range x {
		x[i] = int16((i*i%61 - 30) * 101)
	}
	s := NewAdaptiveSelector(block.BlockCodecBalanced)
	key := chunkKey(4, wire.DataTypeADC_RAW_INT16, len(x), 256)
	p := profileValues(x, 256)
	encoded := columnar.RankedIfSmaller(x, len(x)*2)
	require.NotEmpty(t, encoded)
	s.chunks[key] = adaptiveChoice{profile: p, algo: wire.AlgoPredictiveRice}
	for i := range 2 {
		s.observeRanked(key, s.chunks[key].ranked, 2*len(encoded), encoded, wire.AlgoColumnar)
		require.Equal(t, uint8(i+1), s.chunks[key].ranked.wins)
	}
	for range 7 {
		got, ok := tryRanked(s, key, s.chunks[key], p, x)
		require.True(t, ok)
		require.Equal(t, encoded, got.Payload)
	}
	_, ok := tryRanked(s, key, s.chunks[key], p, x)
	require.False(t, ok)
	s.observeRanked(key, s.chunks[key].ranked, 2*len(encoded), encoded, wire.AlgoColumnar)
	_, ok = tryRanked(s, key, s.chunks[key], p, make([]int16, len(x)))
	require.False(t, ok)
	s.observeRanked(key, rankedHistory{}, len(encoded), encoded, wire.AlgoDeltaBitPack)
	require.Zero(t, s.chunks[key].ranked)
}
