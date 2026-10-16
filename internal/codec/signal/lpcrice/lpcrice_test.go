package lpcrice

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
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
		payload, err := EncodeInt32(samples)
		require.NoError(t, err)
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

func TestLPCEncodingGolden(t *testing.T) {
	for _, config := range []struct {
		count  int
		maxK   uint8
		digest string
	}{
		{1, 16, "4315d8d28bf6fbf8c724a921d387e6c7d6ce1a24a4492c3baff21cdd82faf8a4"}, {257, 16, "2ddf0f1653a402efebe7fc90af8ed8d4a274973a0d092d0fed945791a72c7eee"}, {4097, 16, "ee54363d776072e26e52bb425f818802cecb9a5d4843efc7446e52c3f5928c98"}, {8193, 31, "f951d0cbddc27ca3ecced4b6144b8bc9a391e081f398d7712295a5d6e25f8c73"},
	} {
		samples := make([]int32, config.count)
		for i := range samples {
			samples[i] = int32(12000*math.Sin(float64(i)*0.037)) + int32(i%13-6)
			if config.maxK == 31 {
				samples[i] *= 64
			}
			if i%521 == 0 {
				samples[i] = int32(i*7919%65535 - 32768)
			}
		}
		prepared, err := prepare(samples, config.maxK)
		require.NoError(t, err)
		payload := prepared.Encode()
		digest := fmt.Sprintf("%x", sha256.Sum256(payload))
		require.Equal(t, config.digest, digest)
		reused, err := prepareWithPlan(samples, config.maxK, prepared.Plan())
		require.NoError(t, err)
		require.Equal(t, payload, reused.Encode())
		decoded, err := DecodeInt32Range(payload, len(samples), 0, len(samples))
		require.NoError(t, err)
		require.Equal(t, samples, decoded)
	}
}

func legacyChoosePartition(samples []int32, maxK uint8) partitionEncoding {
	bias := partitionMean(samples)
	best := legacyMakeCandidate(samples, bias, []int16{1 << lpcCoefficientShift}, maxK)
	maxOrder := min(lpcOrders[len(lpcOrders)-1], len(samples)-1)
	autocorrelation := partitionAutocorrelation(samples, bias, maxOrder)
	for _, order := range lpcOrders[1:] {
		if order >= len(samples) {
			break
		}
		coefficients, ok := legacyEstimateCoefficients(autocorrelation, order)
		if !ok {
			continue
		}
		candidate := legacyMakeCandidate(samples, bias, coefficients, maxK)
		bestBytes := best.order*6 + int((best.bitCost+7)/8)
		candidateBytes := candidate.order*6 + int((candidate.bitCost+7)/8)
		if candidateBytes < bestBytes {
			best = candidate
		}
	}
	return best
}

func legacyMakeCandidate(samples []int32, bias int32, coefficients []int16, maxK uint8) partitionEncoding {
	order := len(coefficients)
	residuals := make([]uint64, 0, len(samples)-order)
	for i := order; i < len(samples); i++ {
		prediction := predict(samples, i, bias, coefficients)
		residuals = append(residuals, zigZagEncode(int64(samples[i])-prediction))
	}
	k := chooseKExhaustive(residuals, maxK)
	bitCost := encodedBitCost(residuals, k)
	return partitionEncoding{
		order:        order,
		k:            k,
		bias:         bias,
		coefficients: coefficients,
		residuals:    residuals,
		bitCost:      bitCost,
	}
}

func TestLPCPartitionScratchMatchesLegacySelection(t *testing.T) {
	rng := rand.New(rand.NewSource(20261015))
	var scratch []uint64
	var retained []partitionEncoding
	var snapshots [][]uint64
	for _, count := range []int{1, 2, 4, 13, 256, 2048, 17, 512} {
		for mode := 0; mode < 4; mode++ {
			samples := make([]int32, count)
			for i := range samples {
				switch mode {
				case 1:
					samples[i] = int32(12000*math.Sin(float64(i)*0.037)) + int32(i%13)
				case 2:
					samples[i] = rng.Int31() - 1<<30
				case 3:
					if i%2 == 0 {
						samples[i] = math.MinInt32
					} else {
						samples[i] = math.MaxInt32
					}
				}
			}
			for _, maxK := range []uint8{16, 31} {
				want := legacyChoosePartition(samples, maxK)
				got := choosePartitionWithScratch(samples, maxK, &scratch)
				if len(want.residuals) == 0 {
					want.residuals, got.residuals = nil, nil
				}
				require.Equal(t, want, got, "count=%d mode=%d maxK=%d", count, mode, maxK)
				retained = append(retained, got)
				snapshots = append(snapshots, append([]uint64(nil), got.residuals...))
			}
		}
	}
	for i, candidate := range retained {
		if len(candidate.residuals) > 0 {
			require.Equal(t, snapshots[i], candidate.residuals, "scratch overwrote a retained partition")
		}
	}
}

func TestLPCPreparedBuffersAndCachedBaseline(t *testing.T) {
	samples := benchmarkSamples(8193)
	prepared, err := PrepareInt32(samples)
	require.NoError(t, err)
	payload := prepared.Encode()
	second := prepared.Encode()
	require.Equal(t, payload, second)
	second[0] ^= 0xff
	require.Equal(t, payload, prepared.Encode(), "Encode results share storage")

	plan := prepared.Plan()
	// Force cached models to lose to the unity first-order baseline.
	for i := range plan.coefficients {
		plan.coefficients[i] = []int16{-1 << lpcCoefficientShift}
	}
	reused, err := PrepareInt32WithPlan(samples, plan)
	require.NoError(t, err)
	for _, partition := range reused.partitions {
		part := samples[partition.start:partition.end]
		want := makeCandidate(part, partitionMean(part), []int16{1 << lpcCoefficientShift}, 31)
		require.Equal(t, want, partition.encoding)
	}
	decoded, err := DecodeInt32Range(reused.Encode(), len(samples), 0, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, decoded)
}

func TestLPCChooseKEdgeCases(t *testing.T) {
	for _, values := range [][]uint64{nil, {0, 0, 0}, {1, 1, 1}, {1 << 55, 1 << 55}, {1 << 63, 1 << 63}} {
		for _, maxK := range []uint8{0, 1, 16, 31} {
			want := chooseKExhaustive(values, maxK)
			k, cost := chooseKAndBitCost(values, maxK)
			require.Equal(t, want, k)
			require.Equal(t, encodedBitCost(values, want), cost)
		}
	}
}

func legacyEstimateCoefficients(r []float64, order int) ([]int16, bool) {
	if r[0] <= 0 || math.IsInf(r[0], 0) {
		return nil, false
	}
	a := make([]float64, order+1)
	a[0] = 1
	errorPower := r[0]
	for i := 1; i <= order; i++ {
		reflection := r[i]
		for j := 1; j < i; j++ {
			reflection -= a[j] * r[i-j]
		}
		reflection /= errorPower
		if math.IsNaN(reflection) || math.IsInf(reflection, 0) || math.Abs(reflection) >= 0.9999 {
			return nil, false
		}
		next := append([]float64(nil), a...)
		for j := 1; j < i; j++ {
			next[j] = a[j] - reflection*a[i-j]
		}
		next[i] = reflection
		a = next
		errorPower *= 1 - reflection*reflection
		if errorPower <= r[0]*1e-12 {
			return nil, false
		}
	}
	coefficients := make([]int16, order)
	for i := range coefficients {
		quantized := math.Round(a[i+1] * (1 << lpcCoefficientShift))
		if quantized < math.MinInt16 || quantized > math.MaxInt16 {
			return nil, false
		}
		coefficients[i] = int16(quantized)
	}
	return coefficients, true
}

func TestCoefficientRecursionMatchesLegacy(t *testing.T) {
	for _, count := range []int{16, 256, 2048} {
		for mode := 0; mode < 3; mode++ {
			samples := benchmarkSamples(count)
			for i := range samples {
				if mode == 1 {
					samples[i] = 123
				} else if mode == 2 {
					samples[i] = int32((i*7919)%65535 - 32768)
				}
			}
			r := partitionAutocorrelation(samples, partitionMean(samples), 12)
			for _, order := range lpcOrders[1:] {
				want, valid := legacyEstimateCoefficients(r, order)
				got, ok := estimateCoefficients(r, order)
				require.Equal(t, valid, ok)
				require.Equal(t, want, got)
			}
		}
	}
}

func legacyPartitionAutocorrelation(samples []int32, bias int32, maxOrder int) []float64 {
	r := make([]float64, maxOrder+1)
	for lag := 0; lag <= maxOrder; lag++ {
		for i := lag; i < len(samples); i++ {
			x := float64(int64(samples[i]) - int64(bias))
			y := float64(int64(samples[i-lag]) - int64(bias))
			r[lag] += x * y
		}
	}
	return r
}

func TestCenteredAutocorrelationMatchesOriginal(t *testing.T) {
	for _, count := range []int{1, 13, 256, 2048, 4097} {
		samples := benchmarkSamples(count)
		for i := range samples {
			if i%17 == 0 {
				samples[i] = math.MinInt32
			} else if i%29 == 0 {
				samples[i] = math.MaxInt32
			}
		}
		bias := partitionMean(samples)
		require.Equal(t, legacyPartitionAutocorrelation(samples, bias, 12), partitionAutocorrelation(samples, bias, 12))
	}
}

func TestPartitionTreeNeverGrowsPayload(t *testing.T) {
	saved := false
	for _, count := range []int{1, 255, 256, 511, 512, 1025, 2048, 4097} {
		samples := make([]int32, count)
		for i := range samples {
			amplitude := int32(2)
			if i%2048 >= 1024 {
				amplitude = 200
			}
			samples[i] = int32(i*7919%31-15)*amplitude + 123456
		}
		prepared, err := PrepareInt32(samples)
		require.NoError(t, err)
		legacySize := lpcHeaderSize
		for _, bounds := range dynamicPartitionRanges(samples) {
			p := choosePartition(samples[bounds[0]:bounds[1]], 31)
			legacySize += lpcPartitionHeader + p.order*6 + int((p.bitCost+7)/8)
		}
		require.LessOrEqual(t, prepared.EncodedSize(), legacySize)
		saved = saved || prepared.EncodedSize() < legacySize
		decoded, err := DecodeInt32Range(prepared.Encode(), count, 0, count)
		require.NoError(t, err)
		require.Equal(t, samples, decoded)
		reused, err := PrepareInt32WithPlan(samples, prepared.Plan())
		require.NoError(t, err)
		require.Equal(t, prepared.Encode(), reused.Encode())
	}
	require.True(t, saved, "fixture should exercise a beneficial split")
}
