package gorilla_test

import (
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