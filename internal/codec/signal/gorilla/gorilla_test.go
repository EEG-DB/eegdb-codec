package gorilla_test

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/gorilla"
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

func TestGorillaRangeDecode(t *testing.T) {
	values32 := []float32{1, 1, 2, 3, 3, 5, 8}
	payload32, err := gorilla.CompressFloat32(values32)
	require.NoError(t, err)
	got32, err := gorilla.DecompressFloat32Range(payload32, len(values32), 2, 6)
	require.NoError(t, err)
	assert.Equal(t, values32[2:6], got32)

	values64 := []float64{1, 1, 2, 3, 3, 5, 8}
	payload64, err := gorilla.CompressFloat64(values64)
	require.NoError(t, err)
	got64, err := gorilla.DecompressFloat64Range(payload64, len(values64), 1, 5)
	require.NoError(t, err)
	assert.Equal(t, values64[1:5], got64)
}
