package codec

import (
	"math"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEncodeInt16SamplesLZ4RoundTrip(t *testing.T) {
	samples := make([]int16, 512)
	for i := range samples {
		t := float64(i) / 512.0
		physical := 100.0 * math.Sin(2*math.Pi*10.0*t)
		d := (physical+500)/1000.0*65535 - 32768
		samples[i] = int16(math.Round(d))
	}

	payload, algo, err := EncodeInt16Samples(samples)
	require.NoError(t, err)
	t.Logf("algo=0x%02x payload=%d raw=%d", algo, len(payload), len(samples)*2)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestEncodeInt16SmallDeltaOrDiscrete(t *testing.T) {
	samples := make([]int16, 1000)
	samples[0] = 100
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int16((i%5)-2)
	}

	payload, algo, err := EncodeInt16Samples(samples)
	require.NoError(t, err)
	assert.Contains(t, []wire.Algo{wire.AlgoDeltaBitPack, wire.AlgoLZ4, wire.AlgoPredictiveRice, wire.AlgoLPCRice, wire.AlgoColumnar}, algo)
	assert.Less(t, len(payload), len(samples)*2)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestEncodeInt32SamplesLZ4RoundTrip(t *testing.T) {
	samples := make([]int32, 256)
	for i := range samples {
		samples[i] = int32(i * 100)
	}

	payload, algo, err := EncodeInt32Samples(samples)
	require.NoError(t, err)

	got, err := DecodeInt32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestSine512LZ4SmallerThanDeltaOnly(t *testing.T) {
	// Use >1 segment window so segmented delta+bitpack does not add EDBS overhead here.
	samples := make([]int16, 2048)
	for i := range samples {
		t := float64(i) / 2048.0
		physical := 100.0 * math.Sin(2*math.Pi*10.0*t)
		d := (physical+500)/1000.0*65535 - 32768
		samples[i] = int16(math.Round(d))
	}

	delta, err := deltabp.DeltaBitPackCompress(samples)
	require.NoError(t, err)

	payload, algo, err := EncodeInt16Samples(samples)
	require.NoError(t, err)
	assert.Contains(t, []wire.Algo{wire.AlgoLZ4, wire.AlgoZstd, wire.AlgoFLAC, wire.AlgoWavPack, wire.AlgoPredictiveRice, wire.AlgoLPCRice}, algo)
	assert.Less(t, len(payload), len(delta))
}

func TestDecodeInt16SamplesRangeWrapped(t *testing.T) {
	samples := make([]int16, 512)
	for i := range samples {
		samples[i] = int16(i * 2)
	}
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecLZ4, 512, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)

	got, err := DecodeInt16SamplesRange(payload, algo, len(samples), 100, 200)
	require.NoError(t, err)
	assert.Equal(t, samples[100:200], got)
}

func TestBestIncludesPredictiveRiceCandidate(t *testing.T) {
	samples := make([]int16, 4096)
	for i := range samples {
		samples[i] = int16(200 + i/8)
	}

	ricePayload, err := rice.EncodePredictiveRiceInt16(samples)
	require.NoError(t, err)
	deltaPayload, err := deltabp.EncodeSegmentedInt16(samples, segment.SamplesForRate(512, segment.DefaultDurationSec))
	require.NoError(t, err)
	assert.Less(t, len(ricePayload), len(deltaPayload))

	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecSmallest, 512, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	assert.Contains(t, []wire.Algo{wire.AlgoPredictiveRice, wire.AlgoLZ4, wire.AlgoZstd, wire.AlgoFLAC, wire.AlgoWavPack, wire.AlgoLPCRice}, algo)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
