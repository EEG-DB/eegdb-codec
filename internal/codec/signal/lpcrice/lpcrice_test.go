package lpcrice

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInt16RoundTripAndRange(t *testing.T) {
	samples := make([]int16, 1700)
	for i := range samples {
		samples[i] = int16(1200*math.Sin(float64(i)*0.037) + 180*math.Sin(float64(i)*0.113))
	}
	payload, err := EncodeInt16(samples)
	require.NoError(t, err)
	assert.Less(t, len(payload), len(samples)*2)

	decoded, err := DecodeInt16Range(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, decoded)

	ranged, err := DecodeInt16Range(payload, len(samples), 497, 1041)
	require.NoError(t, err)
	assert.Equal(t, samples[497:1041], ranged)
}

func TestInt32RoundTripWithLimitsAndPartitions(t *testing.T) {
	samples := make([]int32, 1300)
	for i := range samples {
		samples[i] = int32(4_000_000*math.Sin(float64(i)*0.019)) + int32(i%17-8)
	}
	samples[0], samples[511], samples[512] = math.MinInt32, math.MaxInt32, math.MinInt32
	payload, err := EncodeInt32(samples)
	require.NoError(t, err)
	assert.Equal(t, uint32(3), binary.LittleEndian.Uint32(payload[12:16]))

	decoded, err := DecodeInt32Range(payload, len(samples), 500, 530)
	require.NoError(t, err)
	assert.Equal(t, samples[500:530], decoded)
}

func TestLPCSelectsHigherOrderForSmoothSignal(t *testing.T) {
	samples := make([]int32, lpcRicePartitionSize)
	for i := range samples {
		samples[i] = int32(10000*math.Sin(float64(i)*0.025) + 3000*math.Sin(float64(i)*0.071))
	}
	candidate := choosePartition(samples, 31)
	assert.Greater(t, candidate.order, 1)
}

func TestSizeMatchesEncodedPayload(t *testing.T) {
	samples := make([]int16, 4097)
	for i := range samples {
		samples[i] = int16(2000*math.Sin(float64(i)*0.02)) + int16(i%5)
	}
	size, err := Int16Size(samples)
	require.NoError(t, err)
	payload, err := EncodeInt16(samples)
	require.NoError(t, err)
	assert.Equal(t, len(payload), size)
}

func TestRejectsCorruptPayload(t *testing.T) {
	payload, err := EncodeInt32([]int32{1, 2, 4, 8, 16, 32})
	require.NoError(t, err)

	_, err = DecodeInt32Range(payload[:len(payload)-1], 6, 0, 6)
	assert.Error(t, err)

	badCount := append([]byte(nil), payload...)
	binary.LittleEndian.PutUint32(badCount[8:12], 99)
	_, err = DecodeInt32Range(badCount, 6, 0, 6)
	assert.ErrorContains(t, err, "invalid LPC-Rice header")

	badVersion := append([]byte(nil), payload...)
	badVersion[4]++
	_, err = DecodeInt32Range(badVersion, 6, 0, 6)
	assert.ErrorContains(t, err, "unsupported LPC-Rice version")
}
