package compress

import (
	"encoding/binary"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/segment"
	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAdaptivePredictiveRicePartitionsAndRange(t *testing.T) {
	samples := make([]int32, 700)
	for i := range samples {
		switch {
		case i < 256:
			samples[i] = int32(i * 7)
		case i < 512:
			samples[i] = 1234
		default:
			samples[i] = int32((i*97)%503 - 251)
		}
	}
	payload := encodeAdaptivePredictiveRice(samples, 31, 256)
	assert.Equal(t, byte(predictiveRiceVersion), payload[4])
	assert.Equal(t, uint16(3), binary.LittleEndian.Uint16(payload[14:16]))
	decoded, err := decodePredictiveRice(payload, len(samples), 240, 540)
	require.NoError(t, err)
	assert.Equal(t, samples[240:540], decoded)
}

func TestPredictiveRiceInt16RoundTrip(t *testing.T) {
	samples := make([]int16, 1024)
	for i := range samples {
		// Smooth second-order trend with small periodic EEG-like residuals.
		samples[i] = int16(1000 + i/4 + (i%7 - 3))
	}

	payload, err := EncodePredictiveRiceInt16(samples)
	require.NoError(t, err)
	assert.Less(t, len(payload), len(samples)*2)

	got, err := DecodePredictiveRiceInt16Range(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)

	part, err := DecodePredictiveRiceInt16Range(payload, len(samples), 100, 180)
	require.NoError(t, err)
	assert.Equal(t, samples[100:180], part)
}

func TestPredictiveRiceInt32RoundTrip(t *testing.T) {
	samples := make([]int32, 1024)
	for i := range samples {
		samples[i] = int32(1_000_000 + i*3 + (i%11 - 5))
	}

	payload, err := EncodePredictiveRiceInt32(samples)
	require.NoError(t, err)
	assert.Less(t, len(payload), len(samples)*3)

	got, err := DecodePredictiveRiceInt32Range(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)

	part, err := DecodePredictiveRiceInt32Range(payload, len(samples), 200, 260)
	require.NoError(t, err)
	assert.Equal(t, samples[200:260], part)
}

func TestPredictiveRicePartitionedBeatsSingleK(t *testing.T) {
	samples := make([]int32, 1024)
	x := int32(1000)
	for i := range samples {
		if i < len(samples)/2 {
			x += 1 + int32(i%3-1)
		} else {
			x += int32((i*37)%257) - 128
		}
		samples[i] = x
	}

	payload, err := EncodePredictiveRiceInt32(samples)
	require.NoError(t, err)
	assert.Equal(t, byte(predictiveRiceVersion), payload[4], "adaptive partitioned Rice should be selected")
	assert.Less(t, len(payload), len(samples)*4)

	got, err := DecodePredictiveRiceInt32Range(payload, len(samples), 123, 789)
	require.NoError(t, err)
	assert.Equal(t, samples[123:789], got)
}

func TestBestIncludesPredictiveRiceCandidate(t *testing.T) {
	samples := make([]int16, 4096)
	for i := range samples {
		samples[i] = int16(200 + i/8)
	}

	ricePayload, err := EncodePredictiveRiceInt16(samples)
	require.NoError(t, err)
	deltaPayload, err := encodeSegmentedInt16(samples, segment.SamplesForRate(512))
	require.NoError(t, err)
	assert.Less(t, len(ricePayload), len(deltaPayload))

	payload, algo, err := EncodeInt16SamplesWithCodec(samples, codec.BlockCodecBest, 512)
	require.NoError(t, err)
	assert.Contains(t, []uint8{uint8(wire.AlgoPredictiveRice), uint8(wire.AlgoLZ4), uint8(wire.AlgoZstd), uint8(wire.AlgoFLAC), uint8(wire.AlgoWavPack)}, algo)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}
