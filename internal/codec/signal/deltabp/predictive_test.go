package deltabp

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPredictiveSegmentedInt16RoundTripAndRange(t *testing.T) {
	samples := make([]int16, 1537)
	for i := range samples {
		samples[i] = int16(math.Round(5000*math.Sin(2*math.Pi*10*float64(i)/256))) + int16(i/32)
	}
	payload, err := EncodePredictiveSegmentedInt16(samples, 256)
	require.NoError(t, err)
	assert.True(t, isPredictivePayload(payload))
	got, err := DecodeSegmentedInt16(payload, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
	ranged, err := DecodeSegmentedInt16Range(payload, len(samples), 243, 901)
	require.NoError(t, err)
	assert.Equal(t, samples[243:901], ranged)
}

func TestPredictiveSegmentedInt32RoundTripAndRange(t *testing.T) {
	samples := make([]int32, 777)
	for i := range samples {
		samples[i] = int32(1_000_000 + i*i*3 + i%11 - 5)
	}
	payload, err := EncodePredictiveSegmentedInt32(samples, 128)
	require.NoError(t, err)
	got, err := DecodeSegmentedInt32(payload, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
	ranged, err := DecodeSegmentedInt32Range(payload, len(samples), 111, 700)
	require.NoError(t, err)
	assert.Equal(t, samples[111:700], ranged)
}

func TestPredictiveSegmentChoosesLinearForRamp(t *testing.T) {
	samples := make([]int16, 512)
	for i := range samples {
		samples[i] = int16(1000 + i*3)
	}
	payload, err := EncodePredictiveSegmentedInt16(samples, 256)
	require.NoError(t, err)
	// Container header (10), segment header (8), then predictor byte.
	assert.Equal(t, byte(predictLinear), payload[18])
	assert.Less(t, len(payload), 64)
}

func TestPredictiveSegmentedInt16Extremes(t *testing.T) {
	samples := []int16{math.MinInt16, math.MaxInt16, math.MinInt16, math.MaxInt16, 0}
	payload, err := EncodePredictiveSegmentedInt16(samples, 8)
	require.NoError(t, err)
	got, err := DecodeSegmentedInt16(payload, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
