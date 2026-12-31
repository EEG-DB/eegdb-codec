package rice

import (
	"encoding/binary"
	"fmt"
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
	assert.Equal(t, uint16(3), binary.LittleEndian.Uint16(payload[7:9]))
	decoded, err := DecodePredictiveRiceInt32Range(payload, len(samples), 240, 540)
	require.NoError(t, err)
	assert.Equal(t, samples[240:540], decoded)
}

func TestPredictiveRiceRejectsV1(t *testing.T) {
	payload := encodeAdaptivePredictiveRice([]int32{1, 2, 3, 4}, 31, 256)
	payload[4] = 1
	_, err := DecodePredictiveRiceInt32Range(payload, 4, 0, 4)
	require.ErrorContains(t, err, "unsupported predictive rice version")
}

func TestCompetitionAppendsToReusedFrame(t *testing.T) {
	samples := make([]int32, 2077)
	for i := range samples {
		samples[i] = int32((i*8171)%30031) - 15000
	}
	var c Competition
	ok, err := c.Consider(samples)
	require.NoError(t, err)
	require.True(t, ok)
	want := c.Encode(samples)
	buf := make([]byte, len(want)+9)
	for i := range buf {
		buf[i] = 0xff
	}
	got := c.AppendTo(buf[:8], samples)
	require.Equal(t, []byte{255, 255, 255, 255, 255, 255, 255, 255}, got[:8])
	require.Equal(t, want, got[8:])
	require.Equal(t, byte(255), buf[len(buf)-1])
	require.Equal(t, want, c.AppendTo(nil, samples))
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

// Compare with an exhaustive predictor and bitwise coding reference, including
// predictor ties and partition layout selection.
func TestPredictiveRiceMatchesReferenceEncoding(t *testing.T) {
	for _, count := range []int{1, 2, 255, 256, 257, 512, 513, 1024, 1025, 2048, 2049, 4096} {
		for _, maxK := range []uint8{16, 31} {
			for mode := 0; mode < 4; mode++ {
				samples := make([]int32, count)
				for i := range samples {
					switch mode {
					case 1:
						samples[i] = int32(2000*math.Sin(float64(i)*0.021)) + int32(i%13)
					case 2:
						samples[i] = int32((i*7919)%65535 - 32768)
					case 3:
						if maxK == 16 {
							samples[i] = int32((i%2)*65535 - 32768)
						} else {
							samples[i] = int32((int64(i%2)*2 - 1) * 2147483647)
						}
					}
				}
				want, err := referenceEncodePredictiveRice(samples, maxK)
				require.NoError(t, err)
				var got []byte
				if maxK == 16 {
					narrow := make([]int16, count)
					for i, v := range samples {
						narrow[i] = int16(v)
					}
					got, err = EncodePredictiveRiceInt16(narrow)
				} else {
					got, err = EncodePredictiveRiceInt32(samples)
				}
				require.NoError(t, err)
				require.Equal(t, want, got, "count=%d maxK=%d mode=%d", count, maxK, mode)
				size, err := predictiveRiceSize(samples, maxK)
				require.NoError(t, err)
				require.Equal(t, len(got), size)
				start, end := count/3, count-count/4
				decoded, err := DecodePredictiveRiceInt32Range(got, count, start, end)
				require.NoError(t, err)
				require.Equal(t, samples[start:end], decoded)
			}
		}
	}
}

func referenceEncodePredictiveRice(samples []int32, maxK uint8) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty predictive rice samples")
	}
	partSize := choosePredictiveRicePartitionSize(samples)
	payload := referenceEncodeAdaptivePredictiveRice(samples, maxK, partSize)
	if partSize != predictiveRicePartitionStable {
		stableSize := predictiveRicePayloadSize(samples, maxK, predictiveRicePartitionStable)
		if stableSize > 0 && (len(payload) == 0 || stableSize < len(payload)) {
			payload = referenceEncodeAdaptivePredictiveRice(samples, maxK, predictiveRicePartitionStable)
		}
	}
	if len(payload) == 0 {
		return nil, fmt.Errorf("predictive rice input exceeds wire limits")
	}
	return payload, nil
}

func referenceEncodeAdaptivePredictiveRice(samples []int32, maxK uint8, partSize int) []byte {
	if len(samples) == 0 || partSize <= 0 {
		return nil
	}
	parts := (len(samples) + partSize - 1) / partSize
	if parts > 0xffff || partSize > 0xffff {
		return nil
	}
	out := make([]byte, riceHeaderSize)
	copy(out[:4], predictiveRiceMagic)
	out[4] = predictiveRiceVersion
	binary.LittleEndian.PutUint16(out[5:7], uint16(partSize))
	binary.LittleEndian.PutUint16(out[7:9], uint16(parts))
	for start := 0; start < len(samples); start += partSize {
		end := start + partSize
		if end > len(samples) {
			end = len(samples)
		}
		part := samples[start:end]
		predictor, residuals, k := referenceChooseRicePredictor(part, maxK)
		bw := riceBitWriter{}
		for _, v := range residuals {
			referenceWriteRiceCode(&bw, v, k)
		}
		bits := bw.bytes()
		if p, payload, ok := referenceSparse(part, len(bits)); ok {
			predictor, k, bits = p, sparseK, payload
		}
		out = append(out, predictor|k<<2)
		out = binary.AppendUvarint(out, zigZagEncode64(int64(part[0])))
		out = binary.AppendUvarint(out, uint64(len(bits)))
		out = append(out, bits...)
	}
	return out
}

func referenceSparse(samples []int32, limit int) (uint8, []byte, bool) {
	var best []byte
	var chosen uint8
	found := false
	for _, p := range []uint8{ricePredictPrevious, ricePredictLinear, ricePredictQuadratic, ricePredictZero} {
		if len(samples) < 32 || !sparseCandidate(samples, p) {
			continue
		}
		var codes []byte
		last := -1
		for i, v := range referenceRiceResidualsForPredictor(samples, p) {
			if v != 0 {
				codes = binary.AppendUvarint(codes, uint64(i-last-1))
				codes = binary.AppendUvarint(codes, v)
				last = i
			}
		}
		if last >= 0 && last < len(samples)-2 {
			codes = binary.AppendUvarint(codes, uint64(len(samples)-2-last))
		}
		if len(codes) < limit {
			chosen, best, limit, found = p, codes, len(codes), true
		}
	}
	return chosen, best, found
}

func referenceChooseRicePredictor(samples []int32, maxK uint8) (uint8, []uint64, uint8) {
	bestPredictor := ricePredictPrevious
	bestResiduals := referenceRiceResidualsForPredictor(samples, bestPredictor)
	bestK := referenceChooseRiceK(bestResiduals, maxK)
	bestBits := riceEncodedBitCost(bestResiduals, bestK)
	for _, predictor := range []uint8{ricePredictLinear, ricePredictQuadratic, ricePredictZero} {
		residuals := referenceRiceResidualsForPredictor(samples, predictor)
		k := referenceChooseRiceK(residuals, maxK)
		cost := riceEncodedBitCost(residuals, k)
		if cost < bestBits {
			bestPredictor, bestResiduals, bestK, bestBits = predictor, residuals, k, cost
		}
	}
	return bestPredictor, bestResiduals, bestK
}

func referenceRiceResidualsForPredictor(samples []int32, predictor uint8) []uint64 {
	out := make([]uint64, 0, len(samples)-1)
	for i := 1; i < len(samples); i++ {
		pred := ricePrediction(samples, i, predictor)
		out = append(out, zigZagEncode64(int64(samples[i])-pred))
	}
	return out
}

func referenceChooseRiceK(values []uint64, maxK uint8) uint8 {
	var bestK uint8
	bestBits := uint64(^uint64(0))
	for k := uint8(0); k <= maxK; k++ {
		bits := uint64(0)
		for _, v := range values {
			bits += (v >> k) + 1 + uint64(k)
			if bits >= bestBits {
				break
			}
		}
		if bits < bestBits {
			bestBits = bits
			bestK = k
		}
	}
	return bestK
}

func TestRiceKMatchesExhaustiveSearch(t *testing.T) {
	state := uint64(1234567)
	for _, count := range []int{0, 1, 3, 255, 2047} {
		for mode := 0; mode < 4; mode++ {
			values := make([]uint64, count)
			for i := range values {
				state = state*6364136223846793005 + 1
				switch mode {
				case 1:
					values[i] = state >> 44
				case 2:
					values[i] = state >> 30
				case 3:
					if i%31 == 0 {
						values[i] = state >> 30
					}
				}
			}
			for _, maxK := range []uint8{0, 1, 8, 16, 31} {
				want := uint8(0)
				best := ^uint64(0)
				for k := uint8(0); k <= maxK; k++ {
					cost := riceEncodedBitCost(values, k)
					if cost < best {
						want, best = k, cost
					}
				}
				require.Equal(t, want, testedRiceK(values, maxK), "count=%d mode=%d maxK=%d", count, mode, maxK)
			}
		}
	}
	// C(0) == C(1) for residual 1: ties must select k=0.
	require.Zero(t, testedRiceK([]uint64{1}, 31))
}

func TestInt32EncoderReuseAndSizeLimit(t *testing.T) {
	var encoder Encoder
	var previous, saved []byte
	for _, count := range []int{1, 257, 5000, 31, 2049, 256} {
		samples := make([]int32, count)
		for i := range samples {
			samples[i] = int32(10000*math.Sin(float64(i)*0.07)) + int32(i%17)
		}
		want, err := referenceEncodePredictiveRice(samples, 31)
		require.NoError(t, err)
		for _, limit := range []int{0, 1, len(want), len(want) + 1} {
			got, err := encoder.EncodeIfSmaller(samples, limit)
			require.NoError(t, err)
			if previous != nil {
				require.Equal(t, saved, previous, "reuse mutated an earlier result")
			}
			if limit > 0 && limit <= len(want) {
				require.Nil(t, got)
			} else {
				require.Equal(t, want, got)
				previous, saved = got, append([]byte(nil), got...)
			}
		}
	}
	_, err := encoder.EncodeIfSmaller(nil, 0)
	require.Error(t, err)
}

var benchmarkRicePayload []byte
var benchmarkRiceSize int

func BenchmarkPredictiveRiceOperations(b *testing.B) {
	for _, count := range []int{256, 4096} {
		samples := make([]int32, count)
		for i := range samples {
			samples[i] = int32(10000*math.Sin(float64(i)*0.07)) + int32(i%17)
		}
		b.Run(fmt.Sprintf("samples-%d", count), func(b *testing.B) {
			b.Run("size-int32", func(b *testing.B) {
				b.SetBytes(int64(count * 4))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					size, err := PredictiveRiceInt32Size(samples)
					if err != nil {
						b.Fatal(err)
					}
					benchmarkRiceSize = size
				}
			})
			b.Run("encode-int32", func(b *testing.B) {
				b.SetBytes(int64(count * 4))
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					payload, err := EncodePredictiveRiceInt32(samples)
					if err != nil {
						b.Fatal(err)
					}
					benchmarkRicePayload = payload
				}
			})
		})
	}
}

func referenceWriteRiceCode(bw *riceBitWriter, v uint64, k uint8) {
	q := v >> k
	for i := uint64(0); i < q; i++ {
		bw.writeBit(false)
	}
	bw.writeBit(true)
	if k == 0 {
		return
	}
	rem := v & ((uint64(1) << k) - 1)
	for i := uint8(0); i < k; i++ {
		bw.writeBit((rem & (uint64(1) << i)) != 0)
	}
}

func (w *riceBitWriter) writeBit(v bool) {
	if v {
		w.cur |= 1 << w.n
	}
	w.n++
	if w.n == 8 {
		w.buf = append(w.buf, w.cur)
		w.cur = 0
		w.n = 0
	}
}

func TestRiceWriterMatchesBitwiseEncoding(t *testing.T) {
	for k := uint8(0); k <= 31; k++ {
		for _, quotient := range []uint64{0, 1, 7, 8, 9, 63, 64, 65, 1024} {
			mask := uint64(1)<<k - 1
			value := quotient<<k | (0xa5a5a5a5 & mask)
			if value > math.MaxUint32 {
				continue
			}
			var want riceBitWriter
			samples := []int32{0}
			for i := uint64(0); i < 16; i++ {
				for _, code := range []uint64{i, value} {
					samples = append(samples, int32(zigZagDecode64(code)))
					referenceWriteRiceCode(&want, code, k)
				}
			}
			expected := want.bytes()
			got := make([]byte, len(expected))
			writePartition(got, samples, ricePredictZero, k)
			require.Equal(t, expected, got, "k=%d quotient=%d", k, quotient)
		}
	}
}

func TestRiceSizeAnalysisMatchesReferencePredictors(t *testing.T) {
	for _, count := range []int{1, 2, 256, 2048, 5000} {
		samples := make([]int32, count)
		for i := range samples {
			samples[i] = int32((i*7919)%65535 - 32768)
		}
		for _, maxK := range []uint8{16, 31} {
			wantPredictor, residuals, wantK := referenceChooseRicePredictor(samples, maxK)
			wantCost := riceEncodedBitCost(residuals, wantK)
			if p, payload, ok := referenceSparse(samples, int((wantCost+7)/8)); ok {
				wantPredictor, wantK, wantCost = p, sparseK, uint64(len(payload)*8)
			}
			predictor, k, cost := chooseRicePredictorSize(samples, maxK)
			require.Equal(t, wantPredictor, predictor)
			require.Equal(t, wantK, k)
			require.Equal(t, wantCost, cost)
		}
	}
}

func TestLimitedRiceAnalysisPreservesExactSelection(t *testing.T) {
	var encoder Encoder
	for _, count := range []int{1, 2, 255, 256, 257, 513, 1025, 2049, 4097} {
		for mode := 0; mode < 3; mode++ {
			samples := make([]int32, count)
			for i := range samples {
				if mode == 1 {
					samples[i] = int32(12000 * math.Sin(float64(i)*0.03))
				} else if mode == 2 && i > count/2 {
					samples[i] = int32((i*7919)%65535 - 32768)
				}
			}
			want, err := referenceEncodePredictiveRice(samples, 31)
			require.NoError(t, err)
			for _, limit := range []int{1, len(want) - 1, len(want), len(want) + 1, len(want) + 100, int(^uint(0) >> 1)} {
				got, err := encoder.EncodeIfSmaller(samples, limit)
				require.NoError(t, err)
				if limit <= len(want) {
					require.Nil(t, got)
				} else {
					require.Equal(t, want, got, "count=%d mode=%d limit=%d", count, mode, limit)
				}
			}
		}
	}
}

func TestResidualSearchMatchesPredictorsAtSignedExtremes(t *testing.T) {
	state := uint64(12345)
	for _, count := range []int{1, 2, 3, 4, 160, 1000, 2048} {
		samples := make([]int32, count)
		for i := range samples {
			state = state*6364136223846793005 + 1
			samples[i] = int32(state >> 32)
		}
		for _, predictor := range []uint8{ricePredictPrevious, ricePredictLinear, ricePredictQuadratic, ricePredictZero} {
			want := make([]uint64, count-1)
			for i := 1; i < count; i++ {
				want[i-1] = zigZagEncode64(int64(samples[i]) - ricePrediction(samples, i, predictor))
			}
			got := make([]uint64, count-1)
			sum, ok := fillRiceResiduals(samples, predictor, got, ^uint64(0))
			require.True(t, ok)
			var total uint64
			for _, v := range want {
				total += v
			}
			require.Equal(t, total, sum)
			require.Equal(t, want, got, "count=%d predictor=%d", count, predictor)
		}
	}
}

func TestRiceKMeanSearchMatchesConvexSearch(t *testing.T) {
	state := uint64(99123)
	for shift := uint(0); shift < 64; shift++ {
		values := make([]uint64, 160)
		for i := range values {
			state = state*6364136223846793005 + 1
			values[i] = state >> shift
		}
		for _, maxK := range []uint8{0, 1, 8, 16, 31, 63} {
			require.Equal(t, chooseRiceKBinary(values, maxK), testedRiceK(values, maxK), "shift=%d maxK=%d", shift, maxK)
		}
	}
}

func TestCompactRiceWireAndInvalidMetadata(t *testing.T) {
	// Independent wire fixture: partSize=4, parts=1, previous predictor, k=0,
	// first=1, three ZigZag residuals equal to 2 (001,001,001 in LSB order).
	payload := []byte{'E', 'R', 'C', 'E', 3, 4, 0, 1, 0, 0, 2, 2, 0x24, 0x01}
	got, err := DecodePredictiveRiceInt32Range(payload, 4, 0, 4)
	require.NoError(t, err)
	require.Equal(t, []int32{1, 2, 3, 4}, got)
	got, err = DecodePredictiveRiceInt32Range(payload, 4, 1, 3)
	require.NoError(t, err)
	require.Equal(t, []int32{2, 3}, got)
	for _, bad := range [][]byte{
		append(append([]byte(nil), payload...), 0),
		payload[:11],
		append(append([]byte(nil), payload[:9]...), 128, 2, 2, 0x24, 0x01),
		append(append([]byte(nil), payload[:10]...), 0x80),
		append(append([]byte(nil), payload[:10]...), 0xff, 0xff, 0xff, 0xff, 0x7f, 0),
		append(append([]byte(nil), payload[:11]...), 0xff, 0xff, 0xff, 0xff, 0x7f),
	} {
		_, err := DecodePredictiveRiceInt32Range(bad, 4, 0, 4)
		require.Error(t, err, "payload=%x", bad)
	}
	one, err := EncodePredictiveRiceInt32([]int32{0})
	require.NoError(t, err)
	require.Len(t, one, 12)
	for _, version := range []byte{1, 2, 4} {
		bad := append([]byte(nil), payload...)
		bad[4] = version
		_, err := DecodePredictiveRiceInt32Range(bad, 4, 0, 4)
		require.ErrorContains(t, err, "unsupported predictive rice version")
	}
}

func testedRiceK(v []uint64, k uint8) uint8 { got, _ := PartitionCost(v, k, ^uint64(0)); return got }

func TestRiceReaderWordBoundaries(t *testing.T) {
	for k := uint8(0); k <= 31; k++ {
		for _, q := range []uint64{0, 1, 31, 62, 63, 64, 65, 127, 137} {
			var w riceBitWriter
			v := q<<k | ((uint64(1) << k) - 1)
			referenceWriteRiceCode(&w, v, k)
			referenceWriteRiceCode(&w, 5, 2)
			r := BitReader{data: w.bytes()}
			got, err := r.ReadCode(k)
			require.NoError(t, err)
			require.Equal(t, v, got)
			got, err = r.ReadCode(2)
			require.NoError(t, err)
			require.Equal(t, uint64(5), got)
		}
	}
	for _, data := range [][]byte{nil, make([]byte, 16), {128}, {0, 0, 0, 0, 0, 0, 0, 128, 0}} {
		_, err := (&BitReader{data: data}).ReadCode(31)
		require.Error(t, err)
	}
}

func TestPartitionCostNeverPrunesWinningLayout(t *testing.T) {
	for n := 1; n <= 2047; n = n*2 + 1 {
		for shift := uint(0); shift < 34; shift++ {
			v := make([]uint64, n)
			for i := range v {
				v[i] = uint64((i*73+int(shift))%137) << shift
			}
			for _, maxK := range []uint8{0, 1, 16, 31} {
				want := chooseRiceKBinary(v, maxK)
				cost := riceEncodedBitCost(v, want)
				k, got := PartitionCost(v, maxK, cost)
				require.Equal(t, want, k)
				require.Equal(t, cost, got)
			}
		}
	}
}

type riceBitWriter struct {
	buf []byte
	cur byte
	n   uint8
}

func (w *riceBitWriter) bytes() []byte {
	if w.n == 0 {
		return w.buf
	}
	return append(w.buf, w.cur)
}

func TestPooledRiceRangeOwnership(t *testing.T) {
	for worker := 0; worker < 4; worker++ {
		t.Run(fmt.Sprint(worker), func(t *testing.T) {
			t.Parallel()
			for _, n := range []int{1, 257, 2049, maxPooledSamples, maxPooledSamples + 1, 512} {
				samples := make([]int16, n)
				for i := range samples {
					samples[i] = int16(i*i + worker)
				}
				payload, err := EncodePredictiveRiceInt16(samples)
				require.NoError(t, err)
				size, err := PredictiveRiceInt16Size(samples)
				require.NoError(t, err)
				require.Len(t, payload, size)
				_, err = EncodePredictiveRiceInt16(make([]int16, n))
				require.NoError(t, err)
				for _, span := range [][2]int{{0, n}, {n / 3, n / 3}, {n / 4, n - n/4}} {
					got, err := DecodePredictiveRiceInt16Range(payload, n, span[0], span[1])
					require.NoError(t, err)
					require.Equal(t, samples[span[0]:span[1]], got)
				}
			}
		})
	}
}

func TestDecodeInt32RangeIntoReusesCapacity(t *testing.T) {
	x := make([]int32, 1200)
	for i := range x {
		x[i] = int32(i*i - 123)
	}
	data, err := EncodePredictiveRiceInt32(x)
	require.NoError(t, err)
	dst := make([]int32, 512)
	got, err := DecodeInt32RangeInto(dst[:10], data, len(x), 200, 712)
	require.NoError(t, err)
	require.Same(t, &dst[0], &got[0])
	require.Equal(t, x[200:712], got)
	full, err := DecodeInt32RangeInto(dst, data, len(x), 0, len(x))
	require.NoError(t, err)
	require.Equal(t, x, full)
	require.Equal(t, x[200:712], got)
}

func TestCompetitionPricesReadDependencies(t *testing.T) {
	var c Competition
	x := make([]int32, 512)
	for i := range x {
		x[i] = int32(i % 7)
	}
	ok, err := c.ConsiderWithPenalty(x, 4)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = c.ConsiderWithPenalty(x, 8)
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = c.Consider(x)
	require.NoError(t, err)
	require.True(t, ok)
	got, err := DecodePredictiveRiceInt32Range(c.Encode(x), len(x), 0, len(x))
	require.NoError(t, err)
	require.Equal(t, x, got)
}
