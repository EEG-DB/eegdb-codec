package adaptivepcm

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdaptiveInt16RoundTripAndRange(t *testing.T) {
	samples := make([]int16, 5000)
	for i := range samples {
		samples[i] = int16(math.Round(1000 * math.Sin(float64(i)*0.013)))
		if i%997 == 0 {
			samples[i] = 30000
		}
	}
	payload, err := EncodeInt16(samples, 512)
	require.NoError(t, err)
	got, err := DecodeInt16Range(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, got)
	part, err := DecodeInt16Range(payload, len(samples), 731, 2444)
	require.NoError(t, err)
	require.Equal(t, samples[731:2444], part)
}

func TestAdaptiveInt32RoundTripAndRange(t *testing.T) {
	samples := make([]int32, 4100)
	for i := range samples {
		samples[i] = int32(i*3 + i%17)
		if i%701 == 0 {
			samples[i] = 8_000_000
		}
	}
	payload, err := EncodeInt32(samples, 300)
	require.NoError(t, err)
	got, err := DecodeInt32Range(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, got)
	part, err := DecodeInt32Range(payload, len(samples), 99, 3001)
	require.NoError(t, err)
	require.Equal(t, samples[99:3001], part)
}

func TestPatchedBitPackSparseExceptions(t *testing.T) {
	samples := make([]int32, 512)
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int32(i%3-1)
	}
	samples[200] += 500000
	samples[201] -= 500000
	payload := encodePatched(samples, 25)
	got, err := decodePatched(payload, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, got)
}
