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
		prepared, err := preparePartitions(samples, config.maxK, true)
		require.NoError(t, err)
		payload := prepared.Encode()
		// Verify the fixed-layout reference encoding while
		// checking that adaptive partitioning does not increase payload size.
		reference := prepareFixedLayout(t, samples, config.maxK)
		referencePayload := reference.Encode()
		digest := fmt.Sprintf("%x", sha256.Sum256(referencePayload))
		require.Equal(t, config.digest, digest)
		referenceDecoded, err := DecodeInt32Range(referencePayload, len(samples), 0, len(samples))
		require.NoError(t, err)
		require.Equal(t, samples, referenceDecoded)
		require.LessOrEqual(t, len(payload), len(referencePayload))
		reused, err := prepareWithPlan(samples, config.maxK, prepared.Plan())
		require.NoError(t, err)
		require.Equal(t, payload, reused.Encode())
		decoded, err := DecodeInt32Range(payload, len(samples), 0, len(samples))
		require.NoError(t, err)
		require.Equal(t, samples, decoded)
	}
}

func referenceChoosePartition(samples []int32, maxK uint8) partitionEncoding {
	bias := partitionMean(samples)
	best := referenceMakeCandidate(samples, bias, []int16{1 << lpcCoefficientShift}, maxK)
	maxOrder := min(lpcOrders[len(lpcOrders)-1], len(samples)-1)
	autocorrelation := partitionAutocorrelation(samples, bias, maxOrder)
	for _, order := range lpcOrders[1:] {
		if order >= len(samples) {
			break
		}
		coefficients, ok := referenceEstimateCoefficients(autocorrelation, order)
		if !ok {
			continue
		}
		candidate := referenceMakeCandidate(samples, bias, coefficients, maxK)
		bestBytes := best.order*6 + int((best.bitCost+7)/8)
		candidateBytes := candidate.order*6 + int((candidate.bitCost+7)/8)
		if candidateBytes < bestBytes {
			best = candidate
		}
	}
	return best
}

func referenceMakeCandidate(samples []int32, bias int32, coefficients []int16, maxK uint8) partitionEncoding {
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

func TestLPCPartitionScratchMatchesReferenceSelection(t *testing.T) {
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
				want := referenceChoosePartition(samples, maxK)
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

func referenceEstimateCoefficients(r []float64, order int) ([]int16, bool) {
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

func TestCoefficientRecursionMatchesReference(t *testing.T) {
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
				want, valid := referenceEstimateCoefficients(r, order)
				got, ok := estimateCoefficients(r, order)
				require.Equal(t, valid, ok)
				require.Equal(t, want, got)
			}
		}
	}
}

func referencePartitionAutocorrelation(samples []int32, bias int32, maxOrder int) []float64 {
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
		require.Equal(t, referencePartitionAutocorrelation(samples, bias, 12), partitionAutocorrelation(samples, bias, 12))
	}
}

func TestProposedPartitionCountBoundsWireLayout(t *testing.T) {
	for _, size := range []int{1, 255, 256, 257, 2048, 8193} {
		values := make([]int16, size)
		for i := range values {
			if i%1024 == 0 {
				values[i] = 30000
			}
		}
		payload, err := EncodeInt16(values)
		require.NoError(t, err)
		require.LessOrEqual(t, int(binary.LittleEndian.Uint32(payload[12:16])), PartitionCount(values))
		wide := make([]int32, size)
		for i, v := range values {
			wide[i] = int32(v)
		}
		require.Equal(t, PartitionCount(values), PartitionCount(wide))
	}
	require.Zero(t, PartitionCount([]int16(nil)))
}

func BenchmarkPartitionCount(b *testing.B) {
	values := benchmarkSamples(30000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		PartitionCount(values)
	}
}

// The pre-merge layout remains an independent size ceiling for every proposal.
func prepareFixedLayout(t testing.TB, samples []int32, maxK uint8) *Prepared {
	t.Helper()
	ranges := dynamicPartitionRanges(samples)
	prepared, err := newPrepared(samples, maxK, lpcRiceLargePartitionSize, len(ranges))
	require.NoError(t, err)
	prepared.layoutCounts = partitionCounts(ranges)
	var scratch []uint64
	for _, bounds := range ranges {
		prepared.addPartition(bounds[0], bounds[1], choosePartitionWithScratch(samples[bounds[0]:bounds[1]], maxK, &scratch))
	}
	return prepared
}

func TestCostMergingNeverExceedsProposedLayout(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	saved := 0
	for caseID := 0; caseID < 12; caseID++ {
		samples := benchmarkSamples(4097 + caseID*113)
		for i := range samples {
			switch caseID % 3 {
			case 0:
				if i%521 == 0 {
					samples[i] += 300000
				}
			case 1:
				if i >= 1200 && i < 1500 {
					samples[i] = int32(rng.Intn(800000) - 400000)
				}
			case 2:
				if i >= 2048 {
					samples[i] += 2000000
				}
			}
		}
		baseline := prepareFixedLayout(t, samples, 31)
		prepared, err := PrepareInt32Smallest(samples)
		require.NoError(t, err)
		require.LessOrEqual(t, prepared.EncodedSize(), baseline.EncodedSize())
		saved += baseline.EncodedSize() - prepared.EncodedSize()
		for _, part := range prepared.partitions {
			require.LessOrEqual(t, part.end-part.start, lpcRiceLargePartitionSize)
		}
		payload := prepared.Encode()
		require.Len(t, payload, prepared.EncodedSize())
		decoded, err := DecodeInt32Range(payload, len(samples), 0, len(samples))
		require.NoError(t, err)
		require.Equal(t, samples, decoded)
		decoded, err = DecodeInt32Range(payload, len(samples), 240, 2200)
		require.NoError(t, err)
		require.Equal(t, samples[240:2200], decoded)
		reused, err := PrepareInt32WithPlan(samples, prepared.Plan())
		require.NoError(t, err)
		require.Equal(t, payload, reused.Encode())
		shifted := append([]int32(nil), samples...)
		for i := range shifted {
			shifted[i] += 53
		}
		reused, err = PrepareInt32WithPlan(shifted, prepared.Plan())
		require.NoError(t, err)
		decoded, err = DecodeInt32Range(reused.Encode(), len(shifted), 0, len(shifted))
		require.NoError(t, err)
		require.Equal(t, shifted, decoded)
	}
	require.Positive(t, saved, "cost search must improve at least one proposal")
	t.Logf("12 synthetic layouts: saved %d bytes", saved)
}

func TestMergedPlanRejectsProposalDrift(t *testing.T) {
	samples := make([]int32, 4096)
	prepared, err := PrepareInt32Smallest(samples)
	require.NoError(t, err)
	samples[512] = 4000000
	_, err = PrepareInt32WithPlan(samples, prepared.Plan())
	require.ErrorContains(t, err, "layout drifted")
}

func BenchmarkBoundaryPlanning(b *testing.B) {
	for _, transient := range []bool{false, true} {
		samples := benchmarkSamples(30000)
		name := "smooth"
		if transient {
			name = "transient"
			for i := 0; i < len(samples); i += 521 {
				samples[i] += 300000
			}
		}
		b.Run(name+"/proposal", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				prepareFixedLayout(b, samples, 31).Encode()
			}
		})
		b.Run(name+"/cost", func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				prepared, err := PrepareInt32Smallest(samples)
				if err != nil {
					b.Fatal(err)
				}
				prepared.Encode()
			}
		})
	}
}

func encodedBitCost(values []uint64, k uint8) uint64 {
	var bits uint64
	for _, value := range values {
		cost := (value >> k) + 1 + uint64(k)
		if ^uint64(0)-bits < cost {
			return ^uint64(0)
		}
		bits += cost
	}
	return bits
}

func TestRelativeEstimateUsesMatchedResiduals(t *testing.T) {
	x := make([]int32, 4096)
	for i := range x {
		x[i] = []int32{100000, -35000, -65000}[i%3] + int32(i%17)
	}
	for _, n := range []int{64, 1023, 1024, 4096} {
		parts := PartitionCount(x[:n])
		got := EstimateRelative(x[:n], parts, 17000)
		if n < 1024 {
			require.Equal(t, EstimateBytes(x[:n], parts), got)
			continue
		}
		require.Positive(t, got)
		require.Less(t, got, n*17/8)
		// The fitted and fixed costs move together with the baseline.
		require.Greater(t, EstimateRelative(x[:n], parts, 18000), got)
	}
	require.Zero(t, EstimateRelative(make([]int16, 1024), 1, 1000))
}

func TestAutocorrelationPreservesLagOrder(t *testing.T) {
	for _, n := range []int{0, 1, 3, 4, 11, 12, 13, 512, 2048} {
		x := make([]float64, n)
		for i := range x {
			x[i] = math.Sin(float64(i)) * 1e7
		}
		for order := 0; order <= 12; order++ {
			got, want := make([]float64, order+1), make([]float64, order+1)
			for run := 0; run < 2; run++ {
				addAutocorrelation(got, x)
				for lag := range want {
					var dot float64
					for i := lag; i < n; i++ {
						dot += x[i-lag] * x[i]
					}
					want[lag] += dot
				}
			}
			require.Equal(t, want, got)
		}
	}
}

func TestResidualsMatchScalarPrediction(t *testing.T) {
	rng := rand.New(rand.NewSource(123))
	x := make([]int32, 2048)
	for i := range x {
		x[i] = int32(rng.Uint32())
	}
	copy(x, []int32{math.MinInt32, math.MaxInt32, -1, 1, 0})
	for _, bias := range []int32{0, math.MinInt32, math.MaxInt32} {
		centered := centerSamples(x, bias, nil)
		for order := 1; order <= 12; order++ {
			c := make([]int16, order)
			for j := range c {
				c[j] = int16(rng.Uint32())
			}
			if order == 1 {
				c[0] = 1 << (lpcCoefficientShift - 1)
			}
			got := make([]uint64, len(x)-order)
			fillResiduals(got, centered, c)
			for i, v := range got {
				j := i + order
				want := zigZagEncode(int64(x[j]) - predict(x, j, bias, c))
				if v != want {
					t.Fatalf("bias=%d order=%d sample=%d got %d want %d", bias, order, j, v, want)
				}
			}
		}
	}
}
