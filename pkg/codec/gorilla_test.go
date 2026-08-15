package codec

import (
	"math"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/gorilla"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGorillaFloat32RoundTrip(t *testing.T) {
	samples := []float32{10.5, 10.52, 10.51, 10.53, 10.53, 10.48}
	data, err := gorilla.CompressFloat32(samples)
	require.NoError(t, err)
	got, err := gorilla.DecompressFloat32(data, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestGorillaFloat64RoundTrip(t *testing.T) {
	samples := []float64{1.5, 1.51, 1.505, 1.505, 2.0}
	data, err := gorilla.CompressFloat64(samples)
	require.NoError(t, err)
	got, err := gorilla.DecompressFloat64(data, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestEncodeFloat32SamplesRoundTrip(t *testing.T) {
	samples := make([]float32, 512)
	for i := range samples {
		t := float64(i) / 512.0
		samples[i] = float32(100.0 * math.Sin(2*math.Pi*10.0*t))
	}
	payload, algo, err := EncodeFloat32Samples(samples)
	require.NoError(t, err)
	got, err := DecodeFloat32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)

	part, err := DecodeFloat32SamplesRange(payload, algo, len(samples), 100, 120)
	require.NoError(t, err)
	assert.Equal(t, samples[100:120], part)
}
