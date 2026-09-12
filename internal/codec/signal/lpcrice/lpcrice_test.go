package lpcrice

import (
	"encoding/binary"
	"math"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func benchmarkSamples(count int) []int32 {
	samples := make([]int32, count)
	for i := range samples {
		samples[i] = int32(200000*math.Sin(float64(i)*0.017) + 50000*math.Sin(float64(i)*0.061))
	}
	return samples
}

func BenchmarkEncodeInt32(b *testing.B) {
	samples := benchmarkSamples(30_000)
	b.ReportAllocs()
	b.SetBytes(int64(len(samples) * 3))
	for b.Loop() {
		_, err := EncodeInt32(samples)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkInt32Size(b *testing.B) {
	samples := benchmarkSamples(30_000)
	b.ReportAllocs()
	b.SetBytes(int64(len(samples) * 3))
	for b.Loop() {
		_, err := Int32Size(samples)
		if err != nil {
			b.Fatal(err)
		}
	}
}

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
	partitionSize := int(binary.LittleEndian.Uint16(payload[6:8]))
	partitions := int(binary.LittleEndian.Uint32(payload[12:16]))
	assert.Equal(t, lpcRiceLargePartitionSize, partitionSize)
	assert.GreaterOrEqual(t, partitions, (len(samples)+partitionSize-1)/partitionSize)
	assert.LessOrEqual(t, partitions, (len(samples)+lpcRiceSmallPartitionSize-1)/lpcRiceSmallPartitionSize)

	decoded, err := DecodeInt32Range(payload, len(samples), 500, 530)
	require.NoError(t, err)
	assert.Equal(t, samples[500:530], decoded)
}

func TestLPCSelectsHigherOrderForSmoothSignal(t *testing.T) {
	samples := make([]int32, 512)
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

func TestPreparedInt32MatchesDirectEncoding(t *testing.T) {
	samples := benchmarkSamples(4097)
	prepared, err := PrepareInt32(samples)
	require.NoError(t, err)

	preparedPayload := prepared.Encode()
	directPayload, err := EncodeInt32(samples)
	require.NoError(t, err)
	assert.Equal(t, directPayload, preparedPayload)
	assert.Equal(t, len(preparedPayload), prepared.EncodedSize())

	decoded, err := DecodeInt32Range(preparedPayload, len(samples), 503, 3001)
	require.NoError(t, err)
	assert.Equal(t, samples[503:3001], decoded)
}

func TestPreparedPlanReusesModelWithoutChangingStablePayload(t *testing.T) {
	samples := benchmarkSamples(10_000)
	prepared, err := PrepareInt32(samples)
	require.NoError(t, err)

	reused, err := PrepareInt32WithPlan(samples, prepared.Plan())
	require.NoError(t, err)
	assert.Equal(t, prepared.Encode(), reused.Encode())
}

func TestPreparedPlanAdaptsRiceParametersToNewSamples(t *testing.T) {
	first := benchmarkSamples(10_000)
	second := append([]int32(nil), first...)
	for index := range second {
		second[index] += int32(index%19 - 9)
	}
	prepared, err := PrepareInt32(first)
	require.NoError(t, err)
	reused, err := PrepareInt32WithPlan(second, prepared.Plan())
	require.NoError(t, err)

	decoded, err := DecodeInt32Range(reused.Encode(), len(second), 0, len(second))
	require.NoError(t, err)
	assert.Equal(t, second, decoded)
}

func TestDynamicPartitionsIsolateTransientFrames(t *testing.T) {
	smooth := benchmarkSamples(10_000)
	smoothRanges := dynamicPartitionRanges(smooth)
	assert.Equal(t, [2]int{0, lpcRiceLargePartitionSize}, smoothRanges[0])

	transient := make([]int32, len(smooth))
	copy(transient, smooth)
	for i := 4_000; i < 4_030; i++ {
		transient[i] += int32(200_000 * math.Sin(float64(i)*0.7))
	}
	transientRanges := dynamicPartitionRanges(transient)
	assert.Less(t, len(transientRanges), (len(transient)+lpcRiceSmallPartitionSize-1)/lpcRiceSmallPartitionSize)
	assert.Contains(t, transientRanges, [2]int{3840, 4096})

	for _, samples := range [][]int32{smooth, transient} {
		prepared, err := PrepareInt32(samples)
		require.NoError(t, err)
		fixed, err := prepareRanges(samples, 31, fixedPartitionRanges(len(samples), legacyPartitionSize(samples)), false)
		require.NoError(t, err)
		assert.LessOrEqual(t, prepared.EncodedSize(), fixed.EncodedSize())
		payload := prepared.Encode()
		assert.Equal(t, uint16(lpcRiceLargePartitionSize), binary.LittleEndian.Uint16(payload[6:8]))
		for _, bounds := range [][2]int{{0, 1}, {3, 10}, {203, 7011}, {9999, 10000}} {
			decoded, err := DecodeInt32Range(payload, len(samples), bounds[0], bounds[1])
			require.NoError(t, err)
			assert.Equal(t, samples[bounds[0]:bounds[1]], decoded)
		}
	}
}

func TestDynamicPartitionsDetectBoundaryTransient(t *testing.T) {
	samples := benchmarkSamples(10_000)
	for index := 4096; index < len(samples); index++ {
		samples[index] += 2_000_000
	}
	assert.Contains(t, dynamicPartitionRanges(samples), [2]int{4096, 4352})
}

func BenchmarkPreparedInt32Encode(b *testing.B) {
	prepared, err := PrepareInt32(benchmarkSamples(30_000))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(30_000 * 3)
	for b.Loop() {
		_ = prepared.Encode()
	}
}

func TestChooseKMatchesExhaustiveSearch(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for trial := 0; trial < 100; trial++ {
		values := make([]uint64, rng.Intn(700))
		for i := range values {
			values[i] = uint64(rng.Int63n(1 << uint(rng.Intn(31))))
		}
		maxK := uint8(rng.Intn(32))
		gotK, gotBits := chooseKAndBitCost(values, maxK)
		wantK := chooseKExhaustive(values, maxK)
		assert.Equal(t, wantK, gotK)
		assert.Equal(t, encodedBitCost(values, wantK), gotBits)
	}
}

func TestBitWriterBulkOperationsMatchSingleBitWrites(t *testing.T) {
	for initialBits := uint8(0); initialBits < 8; initialBits++ {
		for zeros := uint64(0); zeros < 40; zeros++ {
			for bits := uint8(0); bits <= 31; bits++ {
				var bulk, single bitWriter
				for i := uint8(0); i < initialBits; i++ {
					bulk.write(i%2 == 0)
					single.write(i%2 == 0)
				}
				bulk.writeZeros(zeros)
				bulk.writeBits(0x6db6db6d, bits)
				for i := uint64(0); i < zeros; i++ {
					single.write(false)
				}
				for i := uint8(0); i < bits; i++ {
					single.write(0x6db6db6d&(uint64(1)<<i) != 0)
				}
				assert.Equal(t, single.bytes(), bulk.bytes(), "initial=%d zeros=%d bits=%d", initialBits, zeros, bits)
			}
		}
	}
}

func chooseKExhaustive(values []uint64, maxK uint8) uint8 {
	var bestK uint8
	bestBits := ^uint64(0)
	for k := uint8(0); k <= maxK; k++ {
		if cost := encodedBitCost(values, k); cost < bestBits {
			bestK, bestBits = k, cost
		}
	}
	return bestK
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
