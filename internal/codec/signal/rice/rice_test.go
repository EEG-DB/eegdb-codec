package rice

import (
	"encoding/binary"
	"math/rand"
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

func TestPredictiveRiceEncodedSizeInt32IsExact(t *testing.T) {
	cases := [][]int32{
		{42},
		make([]int32, 256),
		make([]int32, 513),
	}
	for i := range cases[1] {
		cases[1][i] = int32(i*7 + i%5)
	}
	for i := range cases[2] {
		cases[2][i] = int32((i*7919)%100003 - 50001)
	}
	for _, samples := range cases {
		want, err := PredictiveRiceEncodedSizeInt32(samples)
		require.NoError(t, err)
		payload, err := EncodePredictiveRiceInt32(samples)
		require.NoError(t, err)
		assert.Equal(t, len(payload), want)
	}
}

func TestChooseRiceKEarlyExitMatchesExhaustiveSearch(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for trial := 0; trial < 2000; trial++ {
		values := make([]uint64, rng.Intn(64))
		for i := range values {
			values[i] = uint64(rng.Uint32()) << uint(rng.Intn(17))
		}
		maxK := uint8(rng.Intn(32))
		assert.Equal(t, chooseRiceKExhaustive(values, maxK), chooseRiceK(values, maxK),
			"trial=%d maxK=%d", trial, maxK)
	}
}

func chooseRiceKExhaustive(values []uint64, maxK uint8) uint8 {
	bestK := uint8(0)
	bestBits := ^uint64(0)
	for k := uint8(0); k <= maxK; k++ {
		bits := riceEncodedBitCost(values, k)
		if bits < bestBits {
			bestK, bestBits = k, bits
		}
	}
	return bestK
}

func TestWriteRiceCodeMatchesBitByBitReference(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	for trial := 0; trial < 1000; trial++ {
		fast := riceBitWriter{}
		reference := riceBitWriter{}
		count := 1 + rng.Intn(128)
		for i := 0; i < count; i++ {
			k := uint8(rng.Intn(24))
			v := uint64(rng.Intn(512)) << k
			if k > 0 {
				v |= rng.Uint64() & ((uint64(1) << k) - 1)
			}
			writeRiceCode(&fast, v, k)
			writeRiceCodeBitByBit(&reference, v, k)
		}
		assert.Equal(t, reference.bytes(), fast.bytes(), "trial=%d", trial)
	}
}

func writeRiceCodeBitByBit(bw *riceBitWriter, v uint64, k uint8) {
	q := v >> k
	for i := uint64(0); i < q; i++ {
		bw.writeBit(false)
	}
	bw.writeBit(true)
	for i := uint8(0); i < k; i++ {
		bw.writeBit(v&(uint64(1)<<i) != 0)
	}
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
