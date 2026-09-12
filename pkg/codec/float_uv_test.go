package codec

import (
	"encoding/binary"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"math"
	"testing"
)

func TestFloat32ExactIntegerizationBitRoundTrip(t *testing.T) {
	const step, offset = 0.1, -100.25
	samples := make([]float32, 2048)
	for index := range samples {
		samples[index] = float32(offset + float64(index%401-200)*step)
	}

	bits, i16, i24, err := IntegerizeFloat32Exact(samples, step, offset)
	require.NoError(t, err)
	require.Equal(t, 16, bits)
	require.Len(t, i16, len(samples))
	require.Nil(t, i24)

	payload, algo, err := EncodeFloat32IntegerizedExact(samples, step, offset, BlockCodecSmallest, 256, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoUVQuantize, algo)
	require.Equal(t, "UVQ2", string(payload[:4]))
	decoded, err := DecodeFloat32Quantized(payload, len(samples))
	require.NoError(t, err)
	for index := range samples {
		require.Equal(t, math.Float32bits(samples[index]), math.Float32bits(decoded[index]), "sample %d", index)
	}
}

func TestFloat64ExactIntegerizationBitRoundTrip(t *testing.T) {
	const step, offset = 0.125, 4096.5
	samples := make([]float64, 1024)
	for index := range samples {
		samples[index] = offset + float64(index-512)*step
	}

	payload, algo, err := EncodeFloat64IntegerizedExact(samples, step, offset, BlockCodecSmallest, 512, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoUVQuantize, algo)
	decoded, err := DecodeFloat64QuantizedRange(payload, len(samples), 100, 200)
	require.NoError(t, err)
	for index := range decoded {
		require.Equal(t, math.Float64bits(samples[index+100]), math.Float64bits(decoded[index]))
	}
}

func TestExactIntegerizationRejectsInexactMapping(t *testing.T) {
	_, _, _, err := IntegerizeFloat32Exact([]float32{0, 0.15}, 0.1, 0)
	require.Error(t, err)
	_, _, _, err = IntegerizeFloat64Exact([]float64{0, math.Pi}, 0.1, 0)
	require.Error(t, err)
}

func TestFloat32LossyIntegerizationHonorsMaximumError(t *testing.T) {
	samples := make([]float32, 4096)
	for index := range samples {
		samples[index] = float32(1_000_000 + 20*math.Sin(2*math.Pi*float64(index)/256))
	}
	const maxError = 0.1
	payload, algo, err := EncodeFloat32IntegerizedLossy(samples, maxError, BlockCodecSmallest, 256, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoUVQuantize, algo)
	decoded, err := DecodeFloat32Quantized(payload, len(samples))
	require.NoError(t, err)
	for index := range samples {
		require.LessOrEqual(t, math.Abs(float64(decoded[index])-float64(samples[index])), maxError, "sample %d", index)
	}
}

func TestLossyIntegerizationCentersLargeDCOffsetIntoInt16(t *testing.T) {
	samples := []float64{1_000_000.0, 1_000_000.25, 999_999.75}
	step, offset, bits, i16, i24, err := IntegerizeFloat64Lossy(samples, 0.01)
	require.NoError(t, err)
	require.Equal(t, 16, bits)
	require.NotZero(t, step)
	require.InDelta(t, 1_000_000.0, offset, 0.01)
	require.Len(t, i16, len(samples))
	require.Nil(t, i24)
}

func TestLossyIntegerizationRejectsUnrepresentableRange(t *testing.T) {
	_, _, _, _, _, err := IntegerizeFloat64Lossy([]float64{-1e9, 1e9}, 1e-6)
	require.Error(t, err)
}

func TestDecodeLegacyUVQ1Payload(t *testing.T) {
	samples := []float32{-1.25, 0, 2.5}
	v2, _, err := EncodeFloat32Quantized(samples, 0.25, BlockCodecSmallest, 256, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	inner := v2[28:]
	v1 := make([]byte, 18+len(inner))
	copy(v1[:4], "UVQ1")
	copy(v1[4:12], v2[4:12])
	v1[12], v1[13] = v2[20], v2[21]
	binary.LittleEndian.PutUint32(v1[14:18], uint32(len(inner)))
	copy(v1[18:], inner)

	decoded, err := DecodeFloat32Quantized(v1, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, decoded)
}

func TestStepPhysFromUVPrecision(t *testing.T) {
	step, err := StepPhysFromUVPrecision(1.0, "V")
	require.NoError(t, err)
	assert.InDelta(t, 1e-6, step, 1e-15)

	step, err = StepPhysFromUVPrecision(0.1, "uV")
	require.NoError(t, err)
	assert.Equal(t, 0.1, step)

	step, err = StepPhysFromUVPrecision(0.1, "mV")
	require.NoError(t, err)
	assert.InDelta(t, 0.0001, step, 1e-15)

	step, err = StepPhysFromUVPrecision(0.1, "nV")
	require.NoError(t, err)
	assert.Equal(t, 100.0, step)

	step, err = StepPhysFromUVPrecision(0.1, "μV")
	require.NoError(t, err)
	assert.Equal(t, 0.1, step)

	_, err = StepPhysFromUVPrecision(0.1, "counts")
	require.Error(t, err)
}

func TestQuantizeFloat32ToIntAutoBits(t *testing.T) {
	bits, i16, i32, err := QuantizeFloat32ToInt([]float32{1e-6}, 1e-6)
	require.NoError(t, err)
	assert.Equal(t, 16, bits)
	require.Len(t, i16, 1)
	assert.Equal(t, int16(1), i16[0])
	assert.Nil(t, i32)

	bits, i16, i32, err = QuantizeFloat32ToInt([]float32{4000.0, -4000.0}, 0.1)
	require.NoError(t, err)
	assert.Equal(t, 24, bits)
	assert.Nil(t, i16)
	require.Len(t, i32, 2)
	assert.Equal(t, int32(40000), i32[0])
}

func TestQuantizeUVRejectsValuesOutsideInt24Range(t *testing.T) {
	_, _, _, err := QuantizeFloat32ToInt([]float32{8388608}, 1)
	require.Error(t, err)

	_, _, _, err = QuantizeFloat64ToInt([]float64{-8388609}, 1)
	require.Error(t, err)
}

func TestQuantizeUVKeepsNegativeInt16Boundary(t *testing.T) {
	bits, values, wider, err := QuantizeFloat64ToInt([]float64{-32768, 32767}, 1)
	require.NoError(t, err)
	require.Equal(t, 16, bits)
	require.Equal(t, []int16{-32768, 32767}, values)
	require.Nil(t, wider)
}

func TestEncodeFloat32QuantizedRoundTrip(t *testing.T) {
	const step = 1e-7
	samples := make([]float32, 512)
	for i := range samples {
		samples[i] = float32((float64(i%100) - 50) * step * 3)
	}
	payload, algo, err := EncodeFloat32Quantized(samples, step, BlockCodecSmallest, 1000, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	assert.Equal(t, wire.AlgoUVQuantize, algo)

	got, err := DecodeFloat32Quantized(payload, len(samples))
	require.NoError(t, err)
	require.Len(t, got, len(samples))
	for i := range samples {
		assert.InDelta(t, float64(samples[i]), float64(got[i]), step/2+1e-15, "i=%d", i)
	}

	part, err := DecodeFloat32QuantizedRange(payload, len(samples), 10, 20)
	require.NoError(t, err)
	assert.Equal(t, got[10:20], part)

	_, err = DecodeFloat32QuantizedRange(append(append([]byte(nil), payload...), 0), len(samples), 10, 20)
	require.Error(t, err)
}

func TestEncodeLossyFloat32UV(t *testing.T) {
	samples := []float32{10e-6, -5e-6, 0, 2.4e-6}
	payload, algo, err := EncodeLossyFloat32(
		samples, LossyCodecUV, 256, wire.DefaultSegmentDurationSec,
		LossyParams{UVPrecision: 0.1},
		"V", BlockCodecSmallest,
	)
	require.NoError(t, err)
	assert.Equal(t, wire.AlgoUVQuantize, algo)
	got, err := DecodeFloat32Quantized(payload, len(samples))
	require.NoError(t, err)
	step := 0.1 * 1e-6
	for i := range samples {
		assert.InDelta(t, float64(samples[i]), float64(got[i]), step/2+1e-15)
	}
}

func TestEncodeLossyFloat64UV(t *testing.T) {
	samples := []float64{-1.2345, 0, 3.1415, 7.7777}
	payload, algo, err := EncodeLossyFloat64(samples, LossyCodecUV, 1000, wire.DefaultSegmentDurationSec, LossyParams{UVPrecision: 0.01}, "uV", BlockCodecSmallest)
	require.NoError(t, err)
	assert.Equal(t, wire.AlgoUVQuantize, algo)
	got, err := DecodeFloat64QuantizedRange(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	for i := range samples {
		assert.InDelta(t, samples[i], got[i], 0.0051)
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
	samples := make([]float32, 2560)
	for i := range samples {
		samples[i] = float32(50e-6 * math.Sin(2*math.Pi*float64(i)/256))
	}
	uv, _, err := EncodeFloat32Quantized(samples, 0.1*1e-6, BlockCodecSmallest, 1000, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	gorilla, _, err := EncodeFloat32SamplesWithCodec(samples, BlockCodecSmallest)
	require.NoError(t, err)
	assert.Less(t, len(uv), len(gorilla), "uv quantize should beat gorilla on smooth EEG")
}
