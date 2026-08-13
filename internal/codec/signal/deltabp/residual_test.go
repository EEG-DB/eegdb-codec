package deltabp

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResidualSegmentedInt16RoundTrip(t *testing.T) {
	samples := make([]int16, 1025)
	for i := range samples {
		samples[i] = int16(math.Round(12000 * math.Sin(2*math.Pi*float64(i)/37)))
	}
	for _, predictor := range []uint8{predictPrevious, predictLinear} {
		payload, err := EncodeResidualSegmentedInt16(samples, 128, predictor)
		require.NoError(t, err)
		got, err := DecodeSegmentedInt16Range(payload, len(samples), 117, 904)
		require.NoError(t, err)
		assert.Equal(t, samples[117:904], got)
	}
}

func TestResidualSegmentedInt16ModularExtremes(t *testing.T) {
	samples := []int16{math.MinInt16, math.MaxInt16, math.MinInt16, math.MaxInt16, 0, -1, 1}
	for _, predictor := range []uint8{predictPrevious, predictLinear} {
		payload, err := EncodeResidualSegmentedInt16(samples, 4, predictor)
		require.NoError(t, err)
		got, err := DecodeSegmentedInt16(payload, len(samples))
		require.NoError(t, err)
		assert.Equal(t, samples, got)
	}
}

func TestResidualSegmentedInt32ModularExtremes(t *testing.T) {
	samples := []int32{math.MinInt32, math.MaxInt32, math.MinInt32, math.MaxInt32, 0, -1, 1}
	for _, predictor := range []uint8{predictPrevious, predictLinear} {
		payload, err := EncodeResidualSegmentedInt32(samples, 4, predictor)
		require.NoError(t, err)
		got, err := DecodeSegmentedInt32(payload, len(samples))
		require.NoError(t, err)
		assert.Equal(t, samples, got)
	}
}
