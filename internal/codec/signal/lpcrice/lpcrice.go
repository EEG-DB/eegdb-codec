package lpcrice

import (
	"encoding/binary"
	"fmt"
	"math"
)

const (
	lpcRiceMagic         = "ELPC"
	lpcRiceVersion       = 1
	lpcRicePartitionSize = 512
	lpcCoefficientShift  = 12
	lpcHeaderSize        = 16
	lpcPartitionHeader   = 12
)

var lpcOrders = [...]int{1, 2, 4, 8, 12}

// EncodeInt16 encodes signed 16-bit samples as independently decodable LPC
// partitions with Rice-coded residuals.
func EncodeInt16(samples []int16) ([]byte, error) {
	values := make([]int32, len(samples))
	for i, value := range samples {
		values[i] = int32(value)
	}
	return encode(values, 16)
}

// EncodeInt32 encodes signed integer samples. EEGDB uses this entry point for
// 24-bit samples held in int32 values.
func EncodeInt32(samples []int32) ([]byte, error) {
	return encode(samples, 31)
}

// Int16Size returns the exact encoded size without retaining a payload.
func Int16Size(samples []int16) (int, error) {
	values := make([]int32, len(samples))
	for i, value := range samples {
		values[i] = int32(value)
	}
	return encodedSize(values, 16)
}

// Int32Size returns the exact encoded size without retaining a payload.
func Int32Size(samples []int32) (int, error) {
	return encodedSize(samples, 31)
}

// DecodeInt16Range decodes the half-open sample range [start,end).
func DecodeInt16Range(payload []byte, numSamples, start, end int) ([]int16, error) {
	values, err := decodeRange(payload, numSamples, start, end)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(values))
	for i, value := range values {
		if value < math.MinInt16 || value > math.MaxInt16 {
			return nil, fmt.Errorf("LPC-Rice decoded value %d exceeds int16", value)
		}
		out[i] = int16(value)
	}
	return out, nil
}

// DecodeInt32Range decodes the half-open sample range [start,end).
func DecodeInt32Range(payload []byte, numSamples, start, end int) ([]int32, error) {
	return decodeRange(payload, numSamples, start, end)
}

type partitionEncoding struct {
	order        int
	k            uint8
	bias         int32
	coefficients []int16
	warmup       []int32
	residuals    []uint64
	bitCost      uint64
}

func encode(samples []int32, maxK uint8) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty LPC-Rice samples")
	}
	if uint64(len(samples)) > math.MaxUint32 {
		return nil, fmt.Errorf("LPC-Rice input exceeds wire limits")
	}
	parts := (len(samples) + lpcRicePartitionSize - 1) / lpcRicePartitionSize
	out := make([]byte, lpcHeaderSize)
	copy(out[:4], lpcRiceMagic)
	out[4], out[5] = lpcRiceVersion, maxK
	binary.LittleEndian.PutUint16(out[6:8], lpcRicePartitionSize)
	binary.LittleEndian.PutUint32(out[8:12], uint32(len(samples)))
	binary.LittleEndian.PutUint32(out[12:16], uint32(parts))

	for start := 0; start < len(samples); start += lpcRicePartitionSize {
		end := min(start+lpcRicePartitionSize, len(samples))
		candidate := choosePartition(samples[start:end], maxK)
		writer := bitWriter{}
		for _, residual := range candidate.residuals {
			writeRice(&writer, residual, candidate.k)
		}
		bits := writer.bytes()
		header := make([]byte, lpcPartitionHeader)
		binary.LittleEndian.PutUint16(header[0:2], uint16(end-start))
		header[2], header[3] = uint8(candidate.order), candidate.k
		binary.LittleEndian.PutUint32(header[4:8], uint32(candidate.bias))
		binary.LittleEndian.PutUint32(header[8:12], uint32(len(bits)))
		out = append(out, header...)
		for _, coefficient := range candidate.coefficients {
			var encoded [2]byte
			binary.LittleEndian.PutUint16(encoded[:], uint16(coefficient))
			out = append(out, encoded[:]...)
		}
		for _, value := range candidate.warmup {
			var encoded [4]byte
			binary.LittleEndian.PutUint32(encoded[:], uint32(value))
			out = append(out, encoded[:]...)
		}
		out = append(out, bits...)
	}
	return out, nil
}

func encodedSize(samples []int32, maxK uint8) (int, error) {
	if len(samples) == 0 {
		return 0, fmt.Errorf("empty LPC-Rice samples")
	}
	if uint64(len(samples)) > math.MaxUint32 {
		return 0, fmt.Errorf("LPC-Rice input exceeds wire limits")
	}
	size := lpcHeaderSize
	for start := 0; start < len(samples); start += lpcRicePartitionSize {
		end := min(start+lpcRicePartitionSize, len(samples))
		candidate := choosePartition(samples[start:end], maxK)
		size += lpcPartitionHeader + candidate.order*6 + int((candidate.bitCost+7)/8)
	}
	return size, nil
}

func choosePartition(samples []int32, maxK uint8) partitionEncoding {
	bias := partitionMean(samples)
	best := makeCandidate(samples, bias, []int16{1 << lpcCoefficientShift}, maxK)
	maxOrder := min(lpcOrders[len(lpcOrders)-1], len(samples)-1)
	autocorrelation := partitionAutocorrelation(samples, bias, maxOrder)
	for _, order := range lpcOrders[1:] {
		if order >= len(samples) {
			break
		}
		coefficients, ok := estimateCoefficients(autocorrelation, order)
		if !ok {
			continue
		}
		candidate := makeCandidate(samples, bias, coefficients, maxK)
		bestBytes := best.order*6 + int((best.bitCost+7)/8)
		candidateBytes := candidate.order*6 + int((candidate.bitCost+7)/8)
		if candidateBytes < bestBytes {
			best = candidate
		}
	}
	return best
}

func makeCandidate(samples []int32, bias int32, coefficients []int16, maxK uint8) partitionEncoding {
	order := len(coefficients)
	residuals := make([]uint64, 0, len(samples)-order)
	for i := order; i < len(samples); i++ {
		prediction := predict(samples, i, bias, coefficients)
		residuals = append(residuals, zigZagEncode(int64(samples[i])-prediction))
	}
	k, bitCost := chooseKAndBitCost(residuals, maxK)
	return partitionEncoding{
		order:        order,
		k:            k,
		bias:         bias,
		coefficients: coefficients,
		warmup:       append([]int32(nil), samples[:order]...),
		residuals:    residuals,
		bitCost:      bitCost,
	}
}

func partitionMean(samples []int32) int32 {
	var sum int64
	for _, value := range samples {
		sum += int64(value)
	}
	return int32(sum / int64(len(samples)))
}

// partitionAutocorrelation computes every lag once so evaluating multiple LPC
// orders does not repeatedly scan the same partition.
func partitionAutocorrelation(samples []int32, bias int32, maxOrder int) []float64 {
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

// estimateCoefficients solves the autocorrelation normal equations with the
// Levinson-Durbin recursion, then stores a fixed-point predictor in the stream.
func estimateCoefficients(r []float64, order int) ([]int16, bool) {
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

func predict(samples []int32, index int, bias int32, coefficients []int16) int64 {
	var sum int64
	for j, coefficient := range coefficients {
		centered := int64(samples[index-1-j]) - int64(bias)
		sum += int64(coefficient) * centered
	}
	half := int64(1 << (lpcCoefficientShift - 1))
	if sum >= 0 {
		sum = (sum + half) >> lpcCoefficientShift
	} else {
		sum = -((-sum + half) >> lpcCoefficientShift)
	}
	return int64(bias) + sum
}

func decodeRange(payload []byte, numSamples, start, end int) ([]int32, error) {
	if start < 0 || end > numSamples || start > end {
		return nil, fmt.Errorf("invalid sample range [%d:%d) for %d samples", start, end, numSamples)
	}
	if numSamples == 0 {
		return nil, nil
	}
	if len(payload) < lpcHeaderSize || string(payload[:4]) != lpcRiceMagic {
		return nil, fmt.Errorf("invalid LPC-Rice payload")
	}
	if payload[4] != lpcRiceVersion {
		return nil, fmt.Errorf("unsupported LPC-Rice version: %d", payload[4])
	}
	maxK := payload[5]
	partSize := int(binary.LittleEndian.Uint16(payload[6:8]))
	encodedSamples := int(binary.LittleEndian.Uint32(payload[8:12]))
	parts := int(binary.LittleEndian.Uint32(payload[12:16]))
	if maxK > 31 || partSize <= 0 || encodedSamples != numSamples || parts <= 0 || parts != (numSamples+partSize-1)/partSize {
		return nil, fmt.Errorf("invalid LPC-Rice header")
	}

	out := make([]int32, 0, end-start)
	offset, sample := lpcHeaderSize, 0
	for partition := 0; partition < parts; partition++ {
		if offset+lpcPartitionHeader > len(payload) {
			return nil, fmt.Errorf("LPC-Rice partition header truncated")
		}
		count := int(binary.LittleEndian.Uint16(payload[offset : offset+2]))
		order, k := int(payload[offset+2]), payload[offset+3]
		bias := int32(binary.LittleEndian.Uint32(payload[offset+4 : offset+8]))
		byteLen := int(binary.LittleEndian.Uint32(payload[offset+8 : offset+12]))
		offset += lpcPartitionHeader
		metadataLen := order * 6
		if count <= 0 || count > partSize || order <= 0 || order > 12 || order > count || k > maxK || metadataLen > len(payload)-offset {
			return nil, fmt.Errorf("invalid LPC-Rice partition %d", partition)
		}
		coefficients := make([]int16, order)
		for i := range coefficients {
			coefficients[i] = int16(binary.LittleEndian.Uint16(payload[offset+i*2 : offset+i*2+2]))
		}
		offset += order * 2
		warmup := make([]int32, order)
		for i := range warmup {
			warmup[i] = int32(binary.LittleEndian.Uint32(payload[offset+i*4 : offset+i*4+4]))
		}
		offset += order * 4
		if byteLen > len(payload)-offset {
			return nil, fmt.Errorf("invalid LPC-Rice partition %d payload", partition)
		}
		partitionEnd := sample + count
		if partitionEnd > numSamples {
			return nil, fmt.Errorf("LPC-Rice has too many samples")
		}
		if partitionEnd > start && sample < end {
			values := make([]int32, count)
			copy(values, warmup)
			reader := bitReader{data: payload[offset : offset+byteLen]}
			for i := order; i < count; i++ {
				mapped, err := readRice(&reader, k)
				if err != nil {
					return nil, err
				}
				value := predict(values, i, bias, coefficients) + zigZagDecode(mapped)
				if value < math.MinInt32 || value > math.MaxInt32 {
					return nil, fmt.Errorf("LPC-Rice decoded value exceeds int32")
				}
				values[i] = int32(value)
			}
			lo, hi := max(start-sample, 0), min(end-sample, count)
			out = append(out, values[lo:hi]...)
		}
		offset += byteLen
		sample = partitionEnd
	}
	if offset != len(payload) || sample != numSamples || len(out) != end-start {
		return nil, fmt.Errorf("LPC-Rice payload length or sample count mismatch")
	}
	return out, nil
}

func chooseKAndBitCost(values []uint64, maxK uint8) (uint8, uint64) {
	var bestK uint8
	bestBits := ^uint64(0)
	for k := uint8(0); k <= maxK; k++ {
		// Future k values cannot beat their quotient-free lower bound.
		if uint64(len(values))*(uint64(k)+1) >= bestBits {
			break
		}
		cost := encodedBitCost(values, k)
		if cost < bestBits {
			bestK, bestBits = k, cost
		}
	}
	return bestK, bestBits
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

func writeRice(writer *bitWriter, value uint64, k uint8) {
	quotient := value >> k
	for i := uint64(0); i < quotient; i++ {
		writer.write(false)
	}
	writer.write(true)
	for i := uint8(0); i < k; i++ {
		writer.write(value&(uint64(1)<<i) != 0)
	}
}

func readRice(reader *bitReader, k uint8) (uint64, error) {
	var quotient uint64
	for {
		bit, err := reader.read()
		if err != nil {
			return 0, err
		}
		if bit {
			break
		}
		quotient++
	}
	var remainder uint64
	for i := uint8(0); i < k; i++ {
		bit, err := reader.read()
		if err != nil {
			return 0, err
		}
		if bit {
			remainder |= uint64(1) << i
		}
	}
	return quotient<<k | remainder, nil
}

func zigZagEncode(value int64) uint64 { return uint64(value<<1) ^ uint64(value>>63) }
func zigZagDecode(value uint64) int64 { return int64(value>>1) ^ -int64(value&1) }

type bitWriter struct {
	buffer  []byte
	current byte
	used    uint8
}

func (writer *bitWriter) write(value bool) {
	if value {
		writer.current |= 1 << writer.used
	}
	writer.used++
	if writer.used == 8 {
		writer.buffer = append(writer.buffer, writer.current)
		writer.current, writer.used = 0, 0
	}
}

func (writer *bitWriter) bytes() []byte {
	if writer.used == 0 {
		return writer.buffer
	}
	return append(writer.buffer, writer.current)
}

type bitReader struct {
	data []byte
	byte int
	bit  uint8
}

func (reader *bitReader) read() (bool, error) {
	if reader.byte >= len(reader.data) {
		return false, fmt.Errorf("LPC-Rice bitstream truncated")
	}
	value := reader.data[reader.byte]&(1<<reader.bit) != 0
	reader.bit++
	if reader.bit == 8 {
		reader.byte++
		reader.bit = 0
	}
	return value, nil
}
