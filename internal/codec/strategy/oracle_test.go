package strategy

import (
	"math"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/flac"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/wavpack"
	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/adaptivepcm"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/framebp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/raw"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

const oracleSampleRate = 512

type oracleCase struct {
	name   string
	values []int16
}

type oracleMetrics struct {
	cases                int
	topOneMatches        int
	totalRegret          float64
	maxRegret            float64
	maxRegretCase        string
	validatedMatches     int
	validatedTotalRegret float64
	validatedMaxRegret   float64
	validatedMaxCase     string
	estimateError        map[wire.Algo]oracleEstimateError
}

type oracleEstimateError struct {
	observations int
	total        float64
	maximum      float64
}

// TestPCMEstimatorOracleCorpus compares the selector with exhaustive encoding.
// It intentionally reports the baseline instead of imposing a quality target;
// focused estimator tests enforce behavior while this corpus exposes aggregate
// selection accuracy and regret during optimization work.
func TestPCMEstimatorOracleCorpus(t *testing.T) {
	metrics16 := oracleMetrics{estimateError: make(map[wire.Algo]oracleEstimateError)}
	for _, testCase := range int16OracleCorpus() {
		t.Run("int16/"+testCase.name, func(t *testing.T) {
			observeInt16Oracle(t, testCase, &metrics16)
		})
	}
	reportOracleMetrics(t, "int16", metrics16, len(int16OracleCorpus()))

	metrics24 := oracleMetrics{estimateError: make(map[wire.Algo]oracleEstimateError)}
	for _, testCase := range int24OracleCorpus() {
		t.Run("int24/"+testCase.name, func(t *testing.T) {
			observeInt24Oracle(t, testCase, &metrics24)
		})
	}
	reportOracleMetrics(t, "int24", metrics24, len(int24OracleCorpus()))
}

func reportOracleMetrics(t *testing.T, dataType string, metrics oracleMetrics, expectedCases int) {
	t.Helper()
	require.Equal(t, expectedCases, metrics.cases)
	t.Logf("%s estimator oracle: cases=%d top1=%d/%d mean_regret=%.2f%% max_regret=%.2f%% case=%s",
		dataType, metrics.cases, metrics.topOneMatches, metrics.cases,
		100*metrics.totalRegret/float64(metrics.cases), 100*metrics.maxRegret, metrics.maxRegretCase)
	t.Logf("%s validated selector: oracle_matches=%d/%d mean_regret=%.2f%% max_regret=%.2f%% case=%s",
		dataType, metrics.validatedMatches, metrics.cases,
		100*metrics.validatedTotalRegret/float64(metrics.cases), 100*metrics.validatedMaxRegret, metrics.validatedMaxCase)
	for _, algo := range []wire.Algo{wire.AlgoDeltaBitPack, wire.AlgoPredictiveRice, wire.AlgoLPCRice, wire.AlgoFrameBitPack, wire.AlgoAdaptivePCM, wire.AlgoFLAC, wire.AlgoWavPack} {
		error := metrics.estimateError[algo]
		if error.observations == 0 {
			continue
		}
		t.Logf("estimate error %s: observations=%d mean=%.2f%% max=%.2f%%",
			algo, error.observations, 100*error.total/float64(error.observations), 100*error.maximum)
	}
}

func observeInt24Oracle(t *testing.T, testCase oracleCase, metrics *oracleMetrics) {
	t.Helper()
	values := make([]int32, len(testCase.values))
	for index, value := range testCase.values {
		values[index] = int32(value) * 64
	}
	segmentSize := segment.SamplesForRate(oracleSampleRate, segment.DefaultDurationSec)
	profile := profileValues(values, segmentSize)
	estimates := estimateInt32Candidates(profile, len(values), segmentSize)
	lpcSize := estimateLPCPayload(profile, len(values), lpcrice.PartitionCount(values))
	estimates = appendIfCompetitive(estimates, wire.AlgoLPCRice, lpcSize, len(values)*3, 1050)
	ranked := rankPayloadEstimates(estimates, SelectionSmallest, wire.AlgoNone)
	require.NotEmpty(t, ranked)

	actual := exhaustiveInt24PayloadSizes(t, values, segmentSize)
	result, err := encodeInt32AdaptiveEstimated(values, oracleSampleRate, segment.DefaultDurationSec, profile, SelectionSmallest, wire.AlgoNone, estimateScales{})
	require.NoError(t, err)
	observeOracleResult(t, testCase.name, estimates, ranked, actual, result, metrics)
}

func observeInt16Oracle(t *testing.T, testCase oracleCase, metrics *oracleMetrics) {
	t.Helper()
	values := testCase.values
	segmentSize := segment.SamplesForRate(oracleSampleRate, segment.DefaultDurationSec)
	profile := profileValues(values, segmentSize)
	estimates := estimateInt16Candidates(profile, len(values), segmentSize)
	lpcSize := estimateLPCPayload(profile, len(values), lpcrice.PartitionCount(values))
	estimates = appendIfCompetitive(estimates, wire.AlgoLPCRice, lpcSize, len(values)*2, 1050)
	ranked := rankPayloadEstimates(estimates, SelectionSmallest, wire.AlgoNone)
	require.NotEmpty(t, ranked)

	actual := exhaustiveInt16PayloadSizes(t, values, segmentSize)
	result, err := encodeInt16AdaptiveEstimated(values, oracleSampleRate, segment.DefaultDurationSec, profile, SelectionSmallest, wire.AlgoNone, estimateScales{})
	require.NoError(t, err)
	observeOracleResult(t, testCase.name, estimates, ranked, actual, result, metrics)
}

func exhaustiveInt24PayloadSizes(t *testing.T, values []int32, segmentSize int) map[wire.Algo]int {
	t.Helper()
	rawPayload, err := raw.EncodeInt24(values)
	require.NoError(t, err)
	sizes := map[wire.Algo]int{wire.AlgoNone: len(rawPayload)}

	delta, err := deltabp.EncodeSegmentedInt32(values, segmentSize)
	require.NoError(t, err)
	delta, _, err = block.Wrap(delta, wire.AlgoDeltaBitPack, block.BlockCodecSmallest)
	require.NoError(t, err)
	sizes[wire.AlgoDeltaBitPack] = len(delta)

	if len(values) >= minPredictiveSamples {
		payload, encodeErr := rice.EncodePredictiveRiceInt32(values)
		require.NoError(t, encodeErr)
		sizes[wire.AlgoPredictiveRice] = len(payload)
		payload, encodeErr = framebp.FrameBitPackCompressInt32(values)
		require.NoError(t, encodeErr)
		sizes[wire.AlgoFrameBitPack] = len(payload)
		lpc, encodeErr := lpcrice.PrepareInt32Smallest(values)
		require.NoError(t, encodeErr)
		sizes[wire.AlgoLPCRice] = lpc.EncodedSize()
	}
	if len(values) >= minAdaptiveSamples {
		payload, encodeErr := adaptivepcm.EncodeInt32(values, segmentSize)
		require.NoError(t, encodeErr)
		sizes[wire.AlgoAdaptivePCM] = len(payload)
	}
	if len(values) >= minContainerSamples {
		if payload, encodeErr := flac.EncodeInt24(values, oracleSampleRate); encodeErr == nil {
			sizes[wire.AlgoFLAC] = len(payload)
		}
		if payload, encodeErr := wavpack.EncodeInt24(values, oracleSampleRate); encodeErr == nil {
			sizes[wire.AlgoWavPack] = len(payload)
		}
	}
	return sizes
}

func observeOracleResult(t *testing.T, caseName string, estimates, ranked []payloadEstimate, actual map[wire.Algo]int, validated adaptivePCMResult, metrics *oracleMetrics) {
	t.Helper()
	oracleAlgo, oracleBytes := smallestOraclePayload(actual)
	selectedBytes, ok := actual[ranked[0].algo]
	require.Truef(t, ok, "estimated winner %s was not encoded by oracle", ranked[0].algo)
	require.Positive(t, oracleBytes)

	regret := float64(selectedBytes-oracleBytes) / float64(oracleBytes)
	metrics.cases++
	metrics.totalRegret += regret
	if ranked[0].algo == oracleAlgo {
		metrics.topOneMatches++
	}
	if regret > metrics.maxRegret {
		metrics.maxRegret, metrics.maxRegretCase = regret, caseName
	}
	validatedRegret := float64(validated.winnerBytes-oracleBytes) / float64(oracleBytes)
	metrics.validatedTotalRegret += validatedRegret
	if validated.plannedAlgo == oracleAlgo {
		metrics.validatedMatches++
	}
	if validatedRegret > metrics.validatedMaxRegret {
		metrics.validatedMaxRegret, metrics.validatedMaxCase = validatedRegret, caseName
	}
	for _, estimate := range estimates {
		actualBytes, exists := actual[estimate.algo]
		if !exists || actualBytes == 0 {
			continue
		}
		relativeError := math.Abs(float64(estimate.bytes-actualBytes)) / float64(actualBytes)
		error := metrics.estimateError[estimate.algo]
		error.observations++
		error.total += relativeError
		if relativeError > error.maximum {
			error.maximum = relativeError
		}
		metrics.estimateError[estimate.algo] = error
	}
	t.Logf("estimated=%s/%d validated=%s/%d oracle=%s/%d regret=%.2f%% validated_regret=%.2f%%",
		ranked[0].algo, selectedBytes, validated.plannedAlgo, validated.winnerBytes, oracleAlgo, oracleBytes, 100*regret, 100*validatedRegret)
}

func exhaustiveInt16PayloadSizes(t *testing.T, values []int16, segmentSize int) map[wire.Algo]int {
	t.Helper()
	sizes := map[wire.Algo]int{wire.AlgoNone: len(raw.EncodeInt16(values))}

	delta, err := deltabp.EncodeSegmentedInt16(values, segmentSize)
	require.NoError(t, err)
	delta, _, err = block.Wrap(delta, wire.AlgoDeltaBitPack, block.BlockCodecSmallest)
	require.NoError(t, err)
	sizes[wire.AlgoDeltaBitPack] = len(delta)

	if len(values) >= minPredictiveSamples {
		payload, encodeErr := rice.EncodePredictiveRiceInt16(values)
		require.NoError(t, encodeErr)
		sizes[wire.AlgoPredictiveRice] = len(payload)
		lpc, encodeErr := lpcrice.PrepareInt16Smallest(values)
		require.NoError(t, encodeErr)
		sizes[wire.AlgoLPCRice] = lpc.EncodedSize()
	}
	if len(values) >= minAdaptiveSamples {
		payload, encodeErr := adaptivepcm.EncodeInt16(values, segmentSize)
		require.NoError(t, encodeErr)
		sizes[wire.AlgoAdaptivePCM] = len(payload)
	}
	if len(values) >= minContainerSamples {
		if payload, encodeErr := flac.EncodeInt16(values, oracleSampleRate); encodeErr == nil {
			sizes[wire.AlgoFLAC] = len(payload)
		}
		if payload, encodeErr := wavpack.EncodeInt16(values, oracleSampleRate); encodeErr == nil {
			sizes[wire.AlgoWavPack] = len(payload)
		}
	}
	return sizes
}

func smallestOraclePayload(sizes map[wire.Algo]int) (wire.Algo, int) {
	bestAlgo, bestBytes := wire.AlgoNone, math.MaxInt
	for algo, bytes := range sizes {
		if bytes < bestBytes || (bytes == bestBytes && candidateCost(algo) < candidateCost(bestAlgo)) {
			bestAlgo, bestBytes = algo, bytes
		}
	}
	return bestAlgo, bestBytes
}

func int16OracleCorpus() []oracleCase {
	const samples = 4096
	cases := []oracleCase{
		{name: "constant", values: make([]int16, samples)},
		{name: "smooth-ramp", values: make([]int16, samples)},
		{name: "sine", values: make([]int16, samples)},
		{name: "plateaus", values: make([]int16, samples)},
		{name: "sparse-spikes", values: make([]int16, samples)},
		{name: "deterministic-noise", values: make([]int16, samples)},
		{name: "mixed-regimes", values: make([]int16, samples)},
	}
	for i := 0; i < samples; i++ {
		cases[1].values[i] = int16(i/8 - 256)
		cases[2].values[i] = int16(math.Round(12000 * math.Sin(2*math.Pi*11*float64(i)/oracleSampleRate)))
		cases[3].values[i] = int16((i/128)%8*500 - 1750)
		cases[4].values[i] = int16(i/32 - 64)
		if i%521 == 0 {
			cases[4].values[i] = int16(30000 - i)
		}
		cases[5].values[i] = int16((i*7919)%65535 - 32768)
		if i < samples/2 {
			cases[6].values[i] = int16(i / 16)
		} else {
			cases[6].values[i] = int16(math.Round(8000*math.Sin(float64(i)*0.19))) + int16((i*97)%401)
		}
	}
	return cases
}

func int24OracleCorpus() []oracleCase {
	return int16OracleCorpus()
}
