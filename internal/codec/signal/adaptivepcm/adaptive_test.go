package adaptivepcm

import (
	"math"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/deltabp"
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
	payload := encodePatched(samples, analyzePatched(samples, 25))
	got, err := decodePatched(payload, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, got)
}

func TestFrameSizeEstimatesMatchEncodedPayloads(t *testing.T) {
	values16 := make([]int16, 512)
	values32 := make([]int32, 512)
	for index := range values16 {
		values16[index] = int16(index/8 + index%5)
		values32[index] = int32(values16[index]) * 64
	}
	delta16, err := deltabp.DeltaBitPackCompress(values16)
	require.NoError(t, err)
	require.Equal(t, len(delta16), deltaFrameSize(values16, 2))
	patch16 := analyzePatched(values16, 17)
	require.Equal(t, len(encodePatched(values16, patch16)), patch16.size)

	delta32, err := deltabp.DeltaBitPackCompressInt32(values32)
	require.NoError(t, err)
	require.Equal(t, len(delta32), deltaFrameSize(values32, 4))
	patch32 := analyzePatched(values32, 25)
	require.Equal(t, len(encodePatched(values32, patch32)), patch32.size)
}
