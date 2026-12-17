package strategy

import (
	"bytes"
	"errors"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/stretchr/testify/require"
	"math"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

func TestEstimatedPlanUsesSuccessfulFallback(t *testing.T) {
	plans := []estimatedPCMPlan{
		{payloadEstimate: payloadEstimate{algo: wire.AlgoDeltaBitPack, bytes: 1}, encode: func() ([]byte, wire.Algo, error) { return nil, 0, errors.New("candidate failed") }},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoPredictiveRice, bytes: 2}, encode: func() ([]byte, wire.Algo, error) { return []byte{1, 2}, wire.AlgoPredictiveRice, nil }},
	}
	result, err := encodeEstimatedPCMPlans(plans, SelectionSmallest, wire.AlgoNone)
	if err != nil {
		t.Fatalf("run candidates: %v", err)
	}
	if result.algo != wire.AlgoPredictiveRice || len(result.payload) != 2 {
		t.Fatalf("result = %s/%v", result.algo, result.payload)
	}
}

func TestBalancedPolicyRequiresMaterialSavings(t *testing.T) {
	candidates := []pcmCandidate{
		{payload: make([]byte, 10000), algo: wire.AlgoNone},
		{payload: make([]byte, 8000), algo: wire.AlgoLZ4},
		{payload: make([]byte, 7700), algo: wire.AlgoZstd},
	}
	balanced, _, err := pickAdaptiveCandidates(candidates, SelectionBalanced)
	if err != nil {
		t.Fatal(err)
	}
	if balanced.algo != wire.AlgoLZ4 {
		t.Fatalf("balanced chose %s", balanced.algo)
	}
	smallest, _, err := pickAdaptiveCandidates(candidates, SelectionSmallest)
	if err != nil {
		t.Fatal(err)
	}
	if smallest.algo != wire.AlgoZstd {
		t.Fatalf("smallest chose %s", smallest.algo)
	}
}

func TestEstimatedPlanEncodesOnlySelectedCandidate(t *testing.T) {
	encoded := make(map[wire.Algo]int)
	plans := []estimatedPCMPlan{
		{payloadEstimate: payloadEstimate{algo: wire.AlgoNone, bytes: 2000}, encode: countingEncoder(encoded, wire.AlgoNone, 2000)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoDeltaBitPack, bytes: 900}, encode: countingEncoder(encoded, wire.AlgoDeltaBitPack, 920)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoPredictiveRice, bytes: 1000}, encode: countingEncoder(encoded, wire.AlgoPredictiveRice, 950)},
	}

	result, err := encodeEstimatedPCMPlans(plans, SelectionSmallest, wire.AlgoNone)
	if err != nil {
		t.Fatal(err)
	}
	if result.algo != wire.AlgoDeltaBitPack {
		t.Fatalf("selected %s", result.algo)
	}
	if encoded[wire.AlgoDeltaBitPack] != 1 || encoded[wire.AlgoPredictiveRice] != 0 || encoded[wire.AlgoNone] != 0 {
		t.Fatalf("encoder calls = %#v", encoded)
	}
}

func TestEstimatedPlanFallsBackToRawWhenCompressionLoses(t *testing.T) {
	encoded := make(map[wire.Algo]int)
	plans := []estimatedPCMPlan{
		{payloadEstimate: payloadEstimate{algo: wire.AlgoNone, bytes: 100}, encode: countingEncoder(encoded, wire.AlgoNone, 100)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoPredictiveRice, bytes: 80}, encode: countingEncoder(encoded, wire.AlgoPredictiveRice, 120)},
	}

	result, err := encodeEstimatedPCMPlans(plans, SelectionSmallest, wire.AlgoNone)
	if err != nil {
		t.Fatal(err)
	}
	if result.algo != wire.AlgoNone || len(result.payload) != 100 {
		t.Fatalf("fallback = %s/%d", result.algo, len(result.payload))
	}
	if encoded[wire.AlgoPredictiveRice] != 1 || encoded[wire.AlgoNone] != 1 {
		t.Fatalf("encoder calls = %#v", encoded)
	}
}

func TestEstimatedSelectorRecognizesSmoothEEG(t *testing.T) {
	values := make([]int16, 4096)
	for i := range values {
		base := 500*math.Sin(2*math.Pi*10*float64(i)/256) + 100*math.Sin(2*math.Pi*2*float64(i)/256)
		values[i] = int16(base + float64((i*17)%13-6))
	}

	result, err := encodeInt16AdaptiveDetailed(values, 256, 1)
	if err != nil {
		t.Fatal(err)
	}
	if result.algo != wire.AlgoZstd && result.algo != wire.AlgoLZ4 && result.algo != wire.AlgoDeltaBitPack {
		t.Fatalf("selected %s", result.algo)
	}
	if len(result.payload) >= len(values) {
		t.Fatalf("payload = %d bytes", len(result.payload))
	}
}

func TestEstimatedPlanValidatesLargePredictionError(t *testing.T) {
	values := make([]int32, 4096)
	for i := range values {
		values[i] = int32(i/32-64) * 64
		if i%521 == 0 {
			values[i] = int32(30000-i) * 64
		}
	}
	segmentSize := segment.SamplesForRate(512, segment.DefaultDurationSec)
	profile := profileValues(values, segmentSize)
	estimates := estimateInt32Candidates(profile, len(values), segmentSize)
	ranked := rankPayloadEstimates(estimates, SelectionSmallest, wire.AlgoNone)
	if ranked[0].algo != wire.AlgoAdaptivePCM {
		t.Fatalf("estimated first = %s", ranked[0].algo)
	}

	result, err := encodeInt32AdaptiveEstimated(values, 512, segment.DefaultDurationSec, profile, SelectionSmallest, wire.AlgoNone, estimateScales{})
	if err != nil {
		t.Fatal(err)
	}
	if result.plannedAlgo == wire.AlgoAdaptivePCM {
		t.Fatalf("validation retained inaccurate %s estimate", result.plannedAlgo)
	}
	if result.winnerBytes >= 500 {
		t.Fatalf("validated payload = %d bytes", result.winnerBytes)
	}
}

func TestBestPoliciesValidateDeltaAgainstExactLPC(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		policy SelectionMode
	}{{"smallest", SelectionSmallest}, {"balanced", SelectionBalanced}} {
		t.Run(testCase.name, func(t *testing.T) {
			encoded := make(map[wire.Algo]int)
			plans := []estimatedPCMPlan{
				{payloadEstimate: payloadEstimate{algo: wire.AlgoNone, bytes: 2000}, encode: countingEncoder(encoded, wire.AlgoNone, 2000)},
				{payloadEstimate: payloadEstimate{algo: wire.AlgoLPCRice, bytes: 900}, encode: countingEncoder(encoded, wire.AlgoLPCRice, 900)},
				{payloadEstimate: payloadEstimate{algo: wire.AlgoPredictiveRice, bytes: 1000}, encode: countingEncoder(encoded, wire.AlgoPredictiveRice, 1000)},
				{payloadEstimate: payloadEstimate{algo: wire.AlgoDeltaBitPack, bytes: 1200}, encode: func() ([]byte, wire.Algo, error) {
					encoded[wire.AlgoDeltaBitPack]++
					return make([]byte, 100), wire.AlgoZstd, nil
				}},
			}

			result, err := encodeEstimatedPCMPlans(plans, testCase.policy, wire.AlgoNone)
			if err != nil {
				t.Fatal(err)
			}
			if result.algo != wire.AlgoZstd || len(result.payload) != 100 {
				t.Fatalf("selected %s/%d", result.algo, len(result.payload))
			}
			if encoded[wire.AlgoLPCRice] != 1 || encoded[wire.AlgoDeltaBitPack] != 1 || encoded[wire.AlgoPredictiveRice] != 0 {
				t.Fatalf("encoder calls = %#v", encoded)
			}
		})
	}
}

func countingEncoder(calls map[wire.Algo]int, algo wire.Algo, size int) func() ([]byte, wire.Algo, error) {
	return func() ([]byte, wire.Algo, error) {
		calls[algo]++
		return make([]byte, size), algo, nil
	}
}

func TestPreparedLPCSelectionMaterializesOnlyWinner(t *testing.T) {
	samples := make([]int16, 512)
	for i := range samples {
		samples[i] = int16(12000 * math.Sin(float64(i)*0.03))
	}
	prepared, err := lpcrice.PrepareInt16(samples)
	require.NoError(t, err)
	want := prepared.Encode()
	for _, otherSize := range []int{len(want) - 1, len(want) + 1} {
		preparedCalls := 0
		plans := []estimatedPCMPlan{
			{payloadEstimate: payloadEstimate{algo: wire.AlgoLPCRice, bytes: 1}, prepareLPC: func() (*lpcrice.Prepared, error) { preparedCalls++; return prepared, nil }},
			{payloadEstimate: payloadEstimate{algo: wire.AlgoDeltaBitPack, bytes: 2}, encode: func() ([]byte, wire.Algo, error) {
				return bytes.Repeat([]byte{7}, otherSize), wire.AlgoDeltaBitPack, nil
			}},
		}
		result, err := encodeEstimatedPCMPlans(plans, SelectionSmallest, wire.AlgoNone)
		require.NoError(t, err)
		require.Equal(t, 1, preparedCalls)
		if otherSize < len(want) {
			require.Equal(t, wire.AlgoDeltaBitPack, result.algo)
			require.Nil(t, result.encodingPlan.lpc)
			require.Equal(t, len(want), result.runnerUpBytes)
		} else {
			require.Equal(t, wire.AlgoLPCRice, result.algo)
			require.Equal(t, want, result.payload)
			require.NotNil(t, result.encodingPlan.lpc)
		}
	}
}

func TestBalancedSkipsExactUncompetitiveDelta(t *testing.T) {
	calls := map[wire.Algo]int{}
	plans := []estimatedPCMPlan{
		{payloadEstimate: payloadEstimate{algo: wire.AlgoNone, bytes: 2000}, encode: countingEncoder(calls, wire.AlgoNone, 2000)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoLPCRice, bytes: 900}, encode: countingEncoder(calls, wire.AlgoLPCRice, 900)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoDeltaBitPack, bytes: 1200, exact: true}, encode: countingEncoder(calls, wire.AlgoDeltaBitPack, 1200)},
	}
	result, err := encodeEstimatedPCMPlans(plans, SelectionBalanced, wire.AlgoNone)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoLPCRice, result.algo)
	require.Zero(t, calls[wire.AlgoDeltaBitPack])
}

func TestBalancedReconsidersAfterLargeMiss(t *testing.T) {
	calls := map[wire.Algo]int{}
	plans := []estimatedPCMPlan{
		{payloadEstimate: payloadEstimate{algo: wire.AlgoNone, bytes: 2000}, encode: countingEncoder(calls, wire.AlgoNone, 2000)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoPredictiveRice, bytes: 930}, encode: countingEncoder(calls, wire.AlgoPredictiveRice, 930)},
		{payloadEstimate: payloadEstimate{algo: wire.AlgoDeltaBitPack, bytes: 900}, encode: countingEncoder(calls, wire.AlgoDeltaBitPack, 1600)},
	}
	result, err := encodeEstimatedPCMPlans(plans, SelectionBalanced, wire.AlgoNone)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoPredictiveRice, result.algo)
	require.Zero(t, calls[wire.AlgoNone])
}

func TestBalancedLPCProbeOnPeriodicSignal(t *testing.T) {
	x := make([]int16, 4096)
	wave := []int16{1000, -350, -650}
	for i := range x {
		x[i] = wave[i%3] + int16(i%17)
	}
	parts := lpcrice.PartitionCount(x)
	p := profileValuesForMode(x, 256, 2, SelectionBalanced)
	projected := lpcrice.EstimateBytes(x, parts)
	require.Positive(t, projected)
	require.Less(t, projected, estimateLPCPayload(p, len(x), parts))
	require.Zero(t, lpcrice.EstimateBytes(make([]int16, 64), 1))
}

func TestBalancedKeepsSmoothPeriodicDeltaWrapper(t *testing.T) {
	x := make([]int16, 5120)
	for i := range x {
		x[i] = int16(4000 * math.Sin(2*math.Pi*10*float64(i)/512))
	}
	audit, err := AuditEstimates(x, 512, 1, SelectionBalanced)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoDeltaBitPack, audit.Selected)
	for _, c := range audit.Candidates {
		if c.Family == audit.Selected {
			require.Equal(t, wire.AlgoZstd, c.Wire)
			return
		}
	}
	t.Fatal("missing selected Delta candidate")
}
