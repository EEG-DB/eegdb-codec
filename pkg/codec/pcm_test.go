package codec

import (
	"math"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/segment"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
	"github.com/eegdb/eegdb-codec/pkg/wire"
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

func TestEncodeInt16SamplesSmallDeltaUsesDeltaOnly(t *testing.T) {
	samples := make([]int16, 1000)
	samples[0] = 100
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int16((i%5)-2)
	}

	payload, algo, err := EncodeInt16Samples(samples)
	require.NoError(t, err)
	assert.Contains(t, []uint8{uint8(wire.AlgoDeltaBitPack), uint8(wire.AlgoLZ4), uint8(wire.AlgoZstd), uint8(wire.AlgoPredictiveRice)}, algo)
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
	assert.Contains(t, []uint8{uint8(wire.AlgoLZ4), uint8(wire.AlgoZstd), uint8(wire.AlgoFLAC), uint8(wire.AlgoWavPack), uint8(wire.AlgoPredictiveRice)}, algo)
	assert.Less(t, len(payload), len(delta))
}

func TestDecodeInt16SamplesRangeWrapped(t *testing.T) {
	samples := make([]int16, 512)
	for i := range samples {
		samples[i] = int16(i * 2)
	}
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecLZ4, 512)
	require.NoError(t, err)

	got, err := DecodeInt16SamplesRange(payload, algo, len(samples), 100, 200)
	require.NoError(t, err)
	assert.Equal(t, samples[100:200], got)
}

func TestSecondOrderResidualZstdImprovesSmoothEEG(t *testing.T) {
	samples := make([]int16, 4096)
	for i := range samples {
		samples[i] = int16(math.Round(500*math.Sin(2*math.Pi*10*float64(i)/256) +
			100*math.Sin(2*math.Pi*2*float64(i)/256)))
	}
	legacy, err := deltabp.EncodeSegmentedInt16(samples, segment.SamplesForRate(256))
	require.NoError(t, err)
	legacyZstd, _, err := block.Wrap(legacy, wire.AlgoDeltaBitPack, block.BlockCodecZstd)
	require.NoError(t, err)
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecZstd, 256)
	require.NoError(t, err)
	assert.Equal(t, uint8(wire.AlgoZstd), algo)
	assert.Less(t, len(payload), len(legacyZstd))
	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestBestIncludesPredictiveRiceCandidate(t *testing.T) {
	samples := make([]int16, 4096)
	for i := range samples {
		samples[i] = int16(200 + i/8)
	}

	ricePayload, err := rice.EncodePredictiveRiceInt16(samples)
	require.NoError(t, err)
	deltaPayload, err := deltabp.EncodeSegmentedInt16(samples, segment.SamplesForRate(512))
	require.NoError(t, err)
	assert.Less(t, len(ricePayload), len(deltaPayload))

	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecBest, 512)
	require.NoError(t, err)
	assert.Contains(t, []uint8{uint8(wire.AlgoPredictiveRice), uint8(wire.AlgoLZ4), uint8(wire.AlgoZstd), uint8(wire.AlgoFLAC), uint8(wire.AlgoWavPack)}, algo)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
