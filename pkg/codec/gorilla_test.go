package codec

import (
	"math"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/gorilla"
	"github.com/eegdb/eegdb-codec/pkg/wire"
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
}

func TestFloat32BestNeverExpandsRawData(t *testing.T) {
	samples := make([]float32, 4096)
	state := uint32(1)
	for i := range samples {
		state = state*1664525 + 1013904223
		// Vary sign, exponent and mantissa while excluding Inf/NaN exponent 255.
		bits := state
		if bits&0x7f800000 == 0x7f800000 {
			bits ^= 0x00800000
		}
		samples[i] = math.Float32frombits(bits)
	}

	payload, algo, err := EncodeFloat32SamplesWithCodec(samples, BlockCodecBest)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(payload), len(samples)*4)
	assert.Equal(t, uint8(wire.AlgoNone), algo)

	got, err := DecodeFloat32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestFloat64BestNeverExpandsRawData(t *testing.T) {
	samples := make([]float64, 2048)
	state := uint64(1)
	for i := range samples {
		state = state*6364136223846793005 + 1442695040888963407
		bits := state
		if bits&0x7ff0000000000000 == 0x7ff0000000000000 {
			bits ^= 0x0010000000000000
		}
		samples[i] = math.Float64frombits(bits)
	}

	payload, algo, err := EncodeFloat64SamplesWithCodec(samples, BlockCodecBest)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(payload), len(samples)*8)
	assert.Equal(t, uint8(wire.AlgoNone), algo)

	got, err := DecodeFloat64Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
