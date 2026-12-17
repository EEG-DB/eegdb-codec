package codec

import (
	"math"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/gorilla"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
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

func TestFloat32AutoUsesExactChannelMapping(t *testing.T) {
	const scale, offset = 0.1, -100.25
	samples := make([]float32, 2048)
	for index := range samples {
		samples[index] = float32(offset + float64(index%401-200)*scale)
	}
	payload, algo, err := EncodeFloat32SamplesAuto(samples, FloatEncodingOptions{
		BlockCodec: BlockCodecSmallest, SampleRate: 256, SegmentDurationSec: 1,
		Scale: scale, Offset: offset,
	})
	require.NoError(t, err)
	require.Equal(t, wire.AlgoUVQuantize, algo)
	decoded, err := DecodeFloat32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	for index := range samples {
		require.Equal(t, math.Float32bits(samples[index]), math.Float32bits(decoded[index]))
	}
}

func TestFloat64BestAutomaticallyIntegerizesIntegerValues(t *testing.T) {
	samples := make([]float64, 2048)
	for index := range samples {
		samples[index] = float64(index / 8)
	}
	payload, algo, err := EncodeFloat64SamplesWithCodec(samples, BlockCodecSmallest)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoUVQuantize, algo)
	decoded, err := DecodeFloat64SamplesRange(payload, algo, len(samples), 100, 200)
	require.NoError(t, err)
	require.Equal(t, samples[100:200], decoded)
}

func TestFloat32AutoLossyHonorsConfiguredError(t *testing.T) {
	samples := make([]float32, 2048)
	for index := range samples {
		samples[index] = float32(50e-6 * math.Sin(2*math.Pi*float64(index)/256))
	}
	payload, algo, err := EncodeFloat32SamplesAuto(samples, FloatEncodingOptions{
		BlockCodec: BlockCodecSmallest, SampleRate: 256, SegmentDurationSec: 1, MaxAbsError: 0.05e-6,
	})
	require.NoError(t, err)
	require.Equal(t, wire.AlgoUVQuantize, algo)
	decoded, err := DecodeFloat32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	for index := range samples {
		require.LessOrEqual(t, math.Abs(float64(samples[index])-float64(decoded[index])), 0.05e-6)
	}
}

func TestFloat32AutoChoosesSmallestExactCandidate(t *testing.T) {
	samples := make([]float32, 4096)
	for index := range samples {
		samples[index] = float32(index / 8)
	}
	options := FloatEncodingOptions{
		BlockCodec: BlockCodecSmallest, SampleRate: 512, SegmentDurationSec: 1,
		Scale: 0.5,
	}
	autoPayload, autoAlgo, err := EncodeFloat32SamplesAuto(samples, options)
	require.NoError(t, err)

	gorillaPayload, _, err := encodeFloat32Gorilla(samples, BlockCodecSmallest)
	require.NoError(t, err)
	metadataUV, _, err := EncodeFloat32IntegerizedExact(samples, 0.5, 0, BlockCodecSmallest, 512, 1)
	require.NoError(t, err)
	integerUV, _, err := EncodeFloat32IntegerizedExact(samples, 1, 0, BlockCodecSmallest, 512, 1)
	require.NoError(t, err)
	wantBytes := min(len(gorillaPayload), min(len(metadataUV), len(integerUV)))
	require.Len(t, autoPayload, wantBytes)

	decoded, err := DecodeFloat32Samples(autoPayload, autoAlgo, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, decoded)
}

func TestFloat32AutoComparesLossyIntegerizationWithGorilla(t *testing.T) {
	samples := make([]float32, 2048)
	for index := range samples {
		samples[index] = float32(1000 + 0.01*math.Sin(float64(index)*0.07))
	}
	options := FloatEncodingOptions{
		BlockCodec: BlockCodecSmallest, SampleRate: 256, SegmentDurationSec: 1,
		MaxAbsError: 0.001,
	}
	autoPayload, _, err := EncodeFloat32SamplesAuto(samples, options)
	require.NoError(t, err)
	lossyPayload, _, err := EncodeFloat32IntegerizedLossy(samples, options.MaxAbsError, BlockCodecSmallest, 256, 1)
	require.NoError(t, err)
	gorillaPayload, _, err := encodeFloat32Gorilla(samples, BlockCodecSmallest)
	require.NoError(t, err)
	require.Len(t, autoPayload, min(len(lossyPayload), len(gorillaPayload)))
}
