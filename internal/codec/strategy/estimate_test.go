package strategy

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestCandidateEstimatesAlwaysIncludeExactRawPayload(t *testing.T) {
	estimates16 := estimateInt16Candidates(SignalProfile{}, 123, 256)
	estimates24 := estimateInt32Candidates(SignalProfile{}, 123, 256)

	require.Equal(t, payloadEstimate{algo: wire.AlgoNone, bytes: 246}, estimates16[0])
	require.Equal(t, payloadEstimate{algo: wire.AlgoNone, bytes: 369}, estimates24[0])
}

func TestCandidatePreFilterDropsExpensiveCodecsForTinySegments(t *testing.T) {
	estimates := estimateInt16Candidates(profileValues([]int16{1, 2, 3, 4}, 256), 4, 256)

	require.Len(t, estimates, 2)
	require.Equal(t, wire.AlgoNone, estimates[0].algo)
	require.Equal(t, wire.AlgoDeltaBitPack, estimates[1].algo)
}

func TestSmoothSignalEstimatePrefersPredictiveCompression(t *testing.T) {
	values := make([]int16, 4096)
	for i := range values {
		values[i] = int16(i / 8)
	}
	estimates := estimateInt16Candidates(profileValues(values, 512), len(values), 512)
	ranked := rankPayloadEstimates(estimates, SelectionSmallest, wire.AlgoNone)

	require.NotEqual(t, wire.AlgoNone, ranked[0].algo)
	require.Less(t, ranked[0].bytes, len(values)*2)
}

func TestDeltaEstimateUsesSegmentBitWidths(t *testing.T) {
	values := make([]int16, 1024)
	for i := range values {
		values[i] = int16(i % 512)
	}
	profile := profileValues(values, 512)

	estimated := estimateDeltaPayload(profile, len(values), 512, 2)
	require.Less(t, estimated, len(values)*2)
	require.Equal(t, uint8(2), profile.segmentDeltaMeanBits)
}

func TestBalancedDeltaEstimateUsesSignalLayerForShortChunks(t *testing.T) {
	values := make([]int16, 256)
	for i := range values {
		values[i] = int16(i / 8)
	}
	profile := profileValues(values, 512)
	estimates := applyPCMPolicyEstimates(estimateInt16Candidates(profile, len(values), 512), profile, len(values), 512, 2, SelectionBalanced)

	require.Equal(t, estimateDeltaSignalPayload(profile, len(values), 512, 2), estimateBytesFor(estimates, wire.AlgoDeltaBitPack))
	require.Equal(t, candidateCost(wire.AlgoDeltaBitPack), estimateCandidateCost(wire.AlgoDeltaBitPack, SelectionBalanced))
}

func TestRiceEstimateUsesSampledCodeLength(t *testing.T) {
	values := make([]int16, 4096)
	for i := range values {
		values[i] = int16(i/8 + i%5 - 2)
	}
	profile := profileValues(values, 512)
	estimated := estimatePredictivePayload(profile, len(values), 2)
	actual, err := rice.EncodePredictiveRiceInt16(values)
	require.NoError(t, err)

	difference := absInt(estimated - len(actual))
	require.LessOrEqual(t, difference*100, len(actual)*20)
}

func TestInt24FrameEstimateUsesExactRangeBitWidth(t *testing.T) {
	values := make([]int32, 1000)
	for i := range values {
		values[i] = 100_000 + int32(i%16)
	}
	estimates := estimateInt32Candidates(profileValues(values, 1000), len(values), 1000)

	var frame payloadEstimate
	for _, estimate := range estimates {
		if estimate.algo == wire.AlgoFrameBitPack {
			frame = estimate
		}
	}
	require.Equal(t, 5+(len(values)*4+7)/8, frame.bytes)
}

func TestBalancedEstimateRequiresMaterialSavings(t *testing.T) {
	estimates := []payloadEstimate{
		{algo: wire.AlgoNone, bytes: 10_000},
		{algo: wire.AlgoDeltaBitPack, bytes: 8_000},
		{algo: wire.AlgoZstd, bytes: 7_700},
	}

	ranked := rankPayloadEstimates(estimates, SelectionBalanced, wire.AlgoNone)
	require.Equal(t, wire.AlgoDeltaBitPack, ranked[0].algo)
}

func TestBalancedUpgradeSavingsScaleWithPayload(t *testing.T) {
	require.True(t, worthwhileUpgrade(10_000, 9_850, 0, 1))
	require.False(t, worthwhileUpgrade(100_000, 99_850, 0, 1))
	require.False(t, worthwhileUpgrade(1_000, 980, 0, 1))
	require.True(t, worthwhileUpgrade(1_000, 999, 2, 1))
}

func TestPreviousWinnerOnlyBreaksEqualEstimate(t *testing.T) {
	estimates := []payloadEstimate{
		{algo: wire.AlgoPredictiveRice, bytes: 1000},
		{algo: wire.AlgoDeltaBitPack, bytes: 1000},
	}

	ranked := rankPayloadEstimates(estimates, SelectionSmallest, wire.AlgoDeltaBitPack)
	require.Equal(t, wire.AlgoDeltaBitPack, ranked[0].algo)
}

func TestPayloadEstimateCalibrationUsesBoundedEMA(t *testing.T) {
	var scales estimateScales
	scales = observeEstimateScale(scales, wire.AlgoPredictiveRice, 500, 1000)
	require.Equal(t, uint16(500), scales[wire.AlgoPredictiveRice])

	scales = observeEstimateScale(scales, wire.AlgoPredictiveRice, 1500, 1000)
	require.Equal(t, uint16(750), scales[wire.AlgoPredictiveRice])
	calibrated := calibratePayloadEstimates([]payloadEstimate{{algo: wire.AlgoPredictiveRice, bytes: 2000}}, scales)
	require.Equal(t, 1500, calibrated[0].bytes)
}

func TestBundleEstimateRejectsCandidatesAboveSeparateBudget(t *testing.T) {
	profile := SignalProfile{
		deltaP90Bits: 12, secondP90Bits: 11, crossPermille: 1000,
		bundleIndependentRiceBitsPermille: 12000,
		bundleReferenceRiceBitsPermille:   12000,
		bundleGraphRiceBitsPermille:       12000,
	}
	estimates := estimateBundleCandidates(profile, 8, 4096, 1000, 512, true)

	require.Equal(t, []payloadEstimate{{algo: wire.AlgoNone, bytes: 1000}}, estimates)
}

func TestBundleEstimateUsesCrossChannelResidual(t *testing.T) {
	closeProfile := SignalProfile{deltaP90Bits: 8, secondP90Bits: 7, crossPermille: 50}
	farProfile := closeProfile
	farProfile.crossPermille = 1000
	closeProfile.bundleGraphRiceBitsPermille = 2000
	farProfile.bundleGraphRiceBitsPermille = 12000
	closeEstimates := estimateBundleCandidates(closeProfile, 4, 4096, 1_000_000, 512, true)
	farEstimates := estimateBundleCandidates(farProfile, 4, 4096, 1_000_000, 512, true)

	require.Less(t, estimateBytesFor(closeEstimates, wire.AlgoGraphRice), estimateBytesFor(farEstimates, wire.AlgoGraphRice))
}

func estimateBytesFor(estimates []payloadEstimate, algo wire.Algo) int {
	for _, estimate := range estimates {
		if estimate.algo == algo {
			return estimate.bytes
		}
	}
	return 0
}

func TestPCMCalibrationRetainsCorrectionAcrossAudits(t *testing.T) {
	for _, algo := range []wire.Algo{wire.AlgoPredictiveRice, wire.AlgoLPCRice} {
		for _, actualBytes := range []int{50, 200} {
			var scales estimateScales
			for audit := 0; audit < 20; audit++ {
				estimates := calibratePayloadEstimates([]payloadEstimate{{algo: algo, bytes: 100}, {algo: wire.AlgoNone, bytes: 1000}}, scales)
				plans := []estimatedPCMPlan{
					{payloadEstimate: estimates[0], encode: func() ([]byte, wire.Algo, error) { return make([]byte, actualBytes), algo, nil }},
					{payloadEstimate: estimates[1], encode: func() ([]byte, wire.Algo, error) { return make([]byte, 1000), wire.AlgoNone, nil }},
				}
				result, err := encodeEstimatedPCMPlans(plans, SelectionSmallest, wire.AlgoNone)
				require.NoError(t, err)
				require.Equal(t, algo, result.plannedAlgo)
				require.Equal(t, 100, result.winnerEstimate)
				scales = observeEstimateScale(scales, result.plannedAlgo, result.winnerBytes, result.winnerEstimate)
				require.Equal(t, uint16(actualBytes*10), scales[algo])
			}
		}
	}
}

// A noisier layout must pay for its extra partitions even if its sampled
// residual distribution is unchanged. The residual discount excludes metadata.
func TestLPCLayoutEstimateSeparatesStructureAndResiduals(t *testing.T) {
	profile := SignalProfile{riceBitsPermille: 8000}
	require.Equal(t, 16+2*24+((4096-4)*8000*920/1000+7999)/8000, estimateLPCPayload(profile, 4096, 2))
	require.Greater(t, estimateLPCPayload(profile, 4096, 8), estimateLPCPayload(profile, 4096, 2))
	require.Zero(t, estimateLPCPayload(profile, 0, 0))
}

func TestBalancedShortDeltaTrialsUsePackedByteBudget(t *testing.T) {
	values := make([]int16, 200)
	for i := range values {
		values[i] = int16((i%50 - 25) * 250)
	}
	profile := profileValues(values, len(values))
	estimates := applyPCMPolicyEstimates(estimateInt16Candidates(profile, len(values), len(values)), profile, len(values), len(values), 2, SelectionBalanced)
	require.Less(t, estimateBytesFor(estimates, wire.AlgoDeltaBitPack), estimateDeltaSignalPayload(profile, len(values), len(values), 2))

	delta, err := deltabp.EncodeSegmentedInt16(values, len(values))
	require.NoError(t, err)
	payload, algo, err := wrapAdaptiveDelta(delta, SelectionBalanced, profile)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoZstd, algo)
	require.Less(t, len(payload), len(delta))
	inner, innerAlgo, err := block.Unwrap(payload, algo, len(delta))
	require.NoError(t, err)
	require.Equal(t, wire.AlgoDeltaBitPack, innerAlgo)
	decoded, err := deltabp.DecodeSegmentedInt16(inner, len(values))
	require.NoError(t, err)
	require.Equal(t, values, decoded)
}

func TestChannelRiceCostsSeparateUnitAndFittedParents(t *testing.T) {
	for _, n := range []int{2, 65, 127, 384, 8192} {
		parent, child := make([]int32, n), make([]int32, n)
		for i := range parent {
			parent[i] = int32((i*7919)%8388608) - 4194304
			child[i] = -2*parent[i] - 1
		}
		unit, graph := channelRiceCosts(child, parent)
		require.Less(t, graph, unit)
		require.Less(t, graph, uint32(4000))
		unit, graph = channelRiceCosts(parent, parent)
		require.Equal(t, uint32(1000), unit)
		require.Equal(t, unit, graph)
	}
}

func TestChannelRiceCostsSilentParent(t *testing.T) {
	unit, graph := channelRiceCosts([]int16{-32768, 32767, 0}, []int16{0, 0, 0})
	require.Positive(t, unit)
	require.Equal(t, unit, graph)
}

func TestRiceCostEarlyExitMatchesFullSearch(t *testing.T) {
	for _, n := range []uint64{1, 63, 384, 2048} {
		for k := uint(0); k < 32; k++ {
			for _, q := range []uint64{2*n - 1, 2 * n, 2*n + 1} {
				sum := q << k
				best := ^uint64(0)
				for shift := uint(0); shift < 32; shift++ {
					best = min(best, n*uint64(shift+1)+(sum>>shift))
				}
				require.Equal(t, uint32(1000*best/n), bestRiceBitsPermille([]uint64{sum}, n))
			}
		}
	}
}
