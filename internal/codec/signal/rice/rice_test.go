package rice

import (
	"encoding/binary"
	"math"
	"testing"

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

func TestPredictiveRiceRejectsV1(t *testing.T) {
	payload := encodeAdaptivePredictiveRice([]int32{1, 2, 3, 4}, 31, 256)
	payload[4] = 1
	_, err := decodePredictiveRice(payload, 4, 0, 4)
	require.ErrorContains(t, err, "unsupported predictive rice version")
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

func TestChoosePredictiveRicePartitionSize(t *testing.T) {
	stable := make([]int32, 8192)
	for i := range stable {
		stable[i] = int32(1000 + i/8 + i%5)
	}
	assert.Equal(t, predictiveRicePartitionStable, choosePredictiveRicePartitionSize(stable))

	nonStationary := append([]int32(nil), stable...)
	for i := 4096; i < len(nonStationary); i++ {
		nonStationary[i] += int32((i * 7919) % 20000)
	}
	assert.Equal(t, predictiveRicePartitionMedium, choosePredictiveRicePartitionSize(nonStationary))

	assert.Equal(t, predictiveRicePartitionSmall, choosePredictiveRicePartitionSize(stable[:200]))
	assert.Equal(t, predictiveRicePartitionMedium, choosePredictiveRicePartitionSize(stable[:500]))
	assert.Equal(t, predictiveRicePartitionLarge, choosePredictiveRicePartitionSize(stable[:900]))
}

func TestPredictiveRiceSizeMatchesPayload(t *testing.T) {
	values16 := make([]int16, 5000)
	values32 := make([]int32, 5000)
	for index := range values16 {
		values16[index] = int16(2000*math.Sin(float64(index)*0.021)) + int16(index%13)
		values32[index] = int32(values16[index])*64 + int32(index%7)
	}

	size16, err := PredictiveRiceInt16Size(values16)
	require.NoError(t, err)
	payload16, err := EncodePredictiveRiceInt16(values16)
	require.NoError(t, err)
	require.Equal(t, len(payload16), size16)

	size32, err := PredictiveRiceInt32Size(values32)
	require.NoError(t, err)
	payload32, err := EncodePredictiveRiceInt32(values32)
	require.NoError(t, err)
	require.Equal(t, len(payload32), size32)
}
