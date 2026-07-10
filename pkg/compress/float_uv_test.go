package compress

import (
	"math"
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStepPhysFromUVPrecision(t *testing.T) {
	step, err := StepPhysFromUVPrecision(1.0, "V")
	require.NoError(t, err)
	assert.InDelta(t, 1e-6, step, 1e-15)

	step, err = StepPhysFromUVPrecision(0.1, "uV")
	require.NoError(t, err)
	assert.Equal(t, 0.1, step)
}

func TestQuantizeFloat32ToIntAutoBits(t *testing.T) {
	bits, i16, i32, err := QuantizeFloat32ToInt([]float32{1e-6}, 1e-6) // 1 µV in Volts @ 1µV
	require.NoError(t, err)
	assert.Equal(t, 16, bits)
	require.Len(t, i16, 1)
	assert.Equal(t, int16(1), i16[0])
	assert.Nil(t, i32)

	// 4000 µV @ 0.1 µV → 40000 counts → int24
	bits, i16, i32, err = QuantizeFloat32ToInt([]float32{4000.0, -4000.0}, 0.1)
	require.NoError(t, err)
	assert.Equal(t, 24, bits)
	assert.Nil(t, i16)
	require.Len(t, i32, 2)
	assert.Equal(t, int32(40000), i32[0])
}

func TestEncodeFloat32QuantizedRoundTrip(t *testing.T) {
	const step = 1e-7 // 0.1 µV in Volts
	samples := make([]float32, 512)
	for i := range samples {
		samples[i] = float32((float64(i%100) - 50) * step * 3)
	}
	payload, algo, err := EncodeFloat32Quantized(samples, step, BlockCodecBest, 1000)
	require.NoError(t, err)
	assert.Equal(t, uint8(common.CompressUVQuantize), algo)

	got, err := DecodeFloat32Quantized(payload, len(samples))
	require.NoError(t, err)
	require.Len(t, got, len(samples))
	for i := range samples {
		assert.InDelta(t, float64(samples[i]), float64(got[i]), step/2+1e-15, "i=%d", i)
	}

	part, err := DecodeFloat32QuantizedRange(payload, len(samples), 10, 20)
	require.NoError(t, err)
	assert.Equal(t, got[10:20], part)
}

func TestEncodeLossyFloat32UV(t *testing.T) {
	samples := []float32{10e-6, -5e-6, 0, 2.4e-6} // Volts
	payload, algo, err := EncodeLossyFloat32(
		samples, LossyCodecUV, 256,
		LossyParams{UVPrecision: 0.1},
		"V", BlockCodecBest,
	)
	require.NoError(t, err)
	assert.Equal(t, uint8(common.CompressUVQuantize), algo)
	got, err := DecodeFloat32Quantized(payload, len(samples))
	require.NoError(t, err)
	step := 0.1 * 1e-6
	for i := range samples {
		assert.InDelta(t, float64(samples[i]), float64(got[i]), step/2+1e-15)
	}
}

func TestParseLossyCodecConfigUV(t *testing.T) {
	c, p, err := ParseLossyCodecConfig("uv0.01")
	require.NoError(t, err)
	assert.Equal(t, LossyCodecUV, c)
	assert.Equal(t, 0.01, p.UVPrecision)
	assert.True(t, c.IsUV())
}

func TestEncodeFloat32QuantizedSmallerThanGorilla(t *testing.T) {
	// Smooth EEG-like signal in Volts (~±50 µV)
	samples := make([]float32, 2560)
	for i := range samples {
		samples[i] = float32(50e-6 * math.Sin(2*math.Pi*float64(i)/256))
	}
	uv, _, err := EncodeFloat32Quantized(samples, 0.1*1e-6, BlockCodecBest, 1000)
	require.NoError(t, err)
	gorilla, _, err := EncodeFloat32SamplesWithCodec(samples, BlockCodecBest)
	require.NoError(t, err)
	assert.Less(t, len(uv), len(gorilla), "uv quantize should beat gorilla on smooth EEG")
}
