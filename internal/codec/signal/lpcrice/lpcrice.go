package lpcrice

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
)

const (
	lpcRiceMagic              = "ELPC"
	lpcRiceVersion            = 2
	lpcRiceSmallPartitionSize = 256
	lpcRiceLargePartitionSize = 2048
	lpcCoefficientShift       = 12
	lpcHeaderSize             = 16
	lpcPartitionHeader        = 12
)

var lpcOrders = [...]int{1, 2, 4, 8, 12}

// EncodeInt16 encodes signed 16-bit samples as independently decodable LPC
// partitions with Rice-coded residuals.
func EncodeInt16(samples []int16) ([]byte, error) {
	prepared, err := PrepareInt16(samples)
	if err != nil {
		return nil, err
	}
	return prepared.Encode(), nil
}

// EncodeInt32 encodes signed integer samples. EEGDB uses this entry point for
// 24-bit samples held in int32 values.
func EncodeInt32(samples []int32) ([]byte, error) {
	prepared, err := PrepareInt32(samples)
	if err != nil {
		return nil, err
	}
	return prepared.Encode(), nil
}

// Int16Size returns the exact encoded size without retaining a payload.
func Int16Size(samples []int16) (int, error) {
	prepared, err := PrepareInt16(samples)
	if err != nil {
		return 0, err
	}
	return prepared.EncodedSize(), nil
}

// Int32Size returns the exact encoded size without retaining a payload.
func Int32Size(samples []int32) (int, error) {
	prepared, err := PrepareInt32(samples)
	if err != nil {
		return 0, err
	}
	return prepared.EncodedSize(), nil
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
	residuals    []uint64
	bitCost      uint64
}

type preparedPartition struct {
	start, end int
	encoding   partitionEncoding
}

// Prepared is an analyzed LPC-Rice payload. Callers may inspect its exact size
// and later encode it without repeating coefficient or residual analysis. The
// source samples must not be mutated until Encode returns.
type Prepared struct {
	samples        []int32
	maxK           uint8
	partitionSize  int
	partitions     []preparedPartition
	size           int
	adaptiveLayout bool
}

// Plan retains the expensive LPC model selection from a prepared chunk. It can
// be applied to a later, similarly shaped chunk while recomputing its bias,
// residuals and Rice parameter from the new samples.
type Plan struct {
	partitionSize  int
	counts         []int
	coefficients   [][]int16
	adaptiveLayout bool
}

// PrepareInt16 analyzes signed 16-bit samples for LPC-Rice encoding.
func PrepareInt16(samples []int16) (*Prepared, error) {
	values := make([]int32, len(samples))
	for i, value := range samples {
		values[i] = int32(value)
	}
	return prepare(values, 16)
}

// PrepareInt32 analyzes INT24-domain samples held in int32 values.
func PrepareInt32(samples []int32) (*Prepared, error) {
	return prepare(samples, 31)
}

// PrepareInt16WithPlan reuses LPC models selected for an earlier stable chunk.
func PrepareInt16WithPlan(samples []int16, plan *Plan) (*Prepared, error) {
	values := make([]int32, len(samples))
	for i, value := range samples {
		values[i] = int32(value)
	}
	return prepareWithPlan(values, 16, plan)
}

// PrepareInt32WithPlan reuses LPC models selected for an earlier stable chunk.
func PrepareInt32WithPlan(samples []int32, plan *Plan) (*Prepared, error) {
	return prepareWithPlan(samples, 31, plan)
}

func prepare(samples []int32, maxK uint8) (*Prepared, error) {
	dynamic, err := prepareRanges(samples, maxK, dynamicPartitionRanges(samples), true)
	if err != nil {
		return nil, err
	}
	fixedSize := legacyPartitionSize(samples)
	fixed, err := prepareRanges(samples, maxK, fixedPartitionRanges(len(samples), fixedSize), false)
	if err != nil {
		return nil, err
	}
	if fixed.EncodedSize() < dynamic.EncodedSize() {
		return fixed, nil
	}
	return dynamic, nil
}

func prepareRanges(samples []int32, maxK uint8, ranges [][2]int, adaptive bool) (*Prepared, error) {
	prepared, err := newPrepared(samples, maxK, lpcRiceLargePartitionSize, len(ranges), adaptive)
	if err != nil {
		return nil, err
	}
	for _, bounds := range ranges {
		prepared.addPartition(bounds[0], bounds[1], choosePartition(samples[bounds[0]:bounds[1]], maxK))
	}
	return prepared, nil
}

func fixedPartitionRanges(sampleCount, partitionSize int) [][2]int {
	ranges := make([][2]int, 0, (sampleCount+partitionSize-1)/partitionSize)
	for start := 0; start < sampleCount; start += partitionSize {
		ranges = append(ranges, [2]int{start, min(start+partitionSize, sampleCount)})
	}
	return ranges
}

func legacyPartitionSize(samples []int32) int {
	var total, maximum uint64
	blocks := 0
	for start := 0; start < len(samples); start += lpcRiceSmallPartitionSize {
		end := min(start+lpcRiceSmallPartitionSize, len(samples))
		var roughness uint64
		for index := start + 1; index < end; index++ {
			delta := int64(samples[index]) - int64(samples[index-1])
			if delta < 0 {
				delta = -delta
			}
			roughness += uint64(delta)
		}
		total += roughness
		maximum = max(maximum, roughness)
		blocks++
	}
	if total > 0 && maximum*uint64(blocks)*1000 >= total*3000 {
		return lpcRiceSmallPartitionSize
	}
	return lpcRiceLargePartitionSize
}

func dynamicPartitionRanges(samples []int32) [][2]int {
	if len(samples) == 0 {
		return nil
	}
	blocks := (len(samples) + lpcRiceSmallPartitionSize - 1) / lpcRiceSmallPartitionSize
	roughness := make([]uint64, blocks)
	peaks := make([]uint64, blocks)
	for block := range roughness {
		start := block * lpcRiceSmallPartitionSize
		end := min(start+lpcRiceSmallPartitionSize, len(samples))
		first := max(1, start)
		for index := first; index < end; index++ {
			delta := int64(samples[index]) - int64(samples[index-1])
			if delta < 0 {
				delta = -delta
			}
			absolute := uint64(delta)
			roughness[block] += absolute
			peaks[block] = max(peaks[block], absolute)
		}
	}
	ordered := append([]uint64(nil), roughness...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i] < ordered[j] })
	median := ordered[len(ordered)/2]
	orderedPeaks := append([]uint64(nil), peaks...)
	sort.Slice(orderedPeaks, func(i, j int) bool { return orderedPeaks[i] < orderedPeaks[j] })
	medianPeak := orderedPeaks[len(orderedPeaks)/2]
	var total uint64
	for _, value := range roughness {
		total += value
	}
	mean := total / uint64(len(roughness))
	isTransient := func(block int) bool {
		value := roughness[block]
		peak := peaks[block]
		peakTransient := (medianPeak == 0 && peak > 0) || (medianPeak > 0 && peak >= medianPeak*8)
		if median == 0 {
			return peakTransient || value > mean && value > 0
		}
		return peakTransient || value >= median*4 && value >= mean*2
	}

	ranges := make([][2]int, 0, blocks)
	for block := 0; block < blocks; {
		start := block * lpcRiceSmallPartitionSize
		if isTransient(block) {
			ranges = append(ranges, [2]int{start, min(start+lpcRiceSmallPartitionSize, len(samples))})
			block++
			continue
		}
		endBlock := block + 1
		for endBlock < blocks && !isTransient(endBlock) && (endBlock-block)*lpcRiceSmallPartitionSize < lpcRiceLargePartitionSize {
			endBlock++
		}
		ranges = append(ranges, [2]int{start, min(endBlock*lpcRiceSmallPartitionSize, len(samples))})
		block = endBlock
	}
	return ranges
}

func prepareWithPlan(samples []int32, maxK uint8, plan *Plan) (*Prepared, error) {
	if plan == nil || plan.partitionSize <= 0 || len(plan.coefficients) == 0 || len(plan.counts) != len(plan.coefficients) {
		return nil, fmt.Errorf("invalid LPC-Rice plan")
	}
	var ranges [][2]int
	if plan.adaptiveLayout {
		ranges = dynamicPartitionRanges(samples)
		if len(ranges) != len(plan.counts) {
			return nil, fmt.Errorf("LPC-Rice frame layout drifted")
		}
		for index, bounds := range ranges {
			if bounds[1]-bounds[0] != plan.counts[index] {
				return nil, fmt.Errorf("LPC-Rice frame layout drifted")
			}
		}
	} else {
		start := 0
		for _, count := range plan.counts {
			ranges = append(ranges, [2]int{start, start + count})
			start += count
		}
		if start != len(samples) {
			return nil, fmt.Errorf("LPC-Rice plan sample count drifted")
		}
	}
	prepared, err := newPrepared(samples, maxK, plan.partitionSize, len(ranges), plan.adaptiveLayout)
	if err != nil {
		return nil, err
	}
	for partition, bounds := range ranges {
		start, end := bounds[0], bounds[1]
		part := samples[start:end]
		coefficients := plan.coefficients[partition]
		if len(coefficients) == 0 || len(coefficients) >= len(part) {
			coefficients = []int16{1 << lpcCoefficientShift}
		}
		bias := partitionMean(part)
		candidate := makeCandidate(part, bias, coefficients, maxK)
		if autocorrelation := partitionAutocorrelation(part, bias, len(coefficients)); len(autocorrelation) > 0 {
			if refreshed, ok := estimateCoefficients(autocorrelation, len(coefficients)); ok {
				candidate = smallerPartitionEncoding(candidate, makeCandidate(part, bias, refreshed, maxK))
			}
		}
		baseline := makeCandidate(part, bias, []int16{1 << lpcCoefficientShift}, maxK)
		candidate = smallerPartitionEncoding(candidate, baseline)
		prepared.addPartition(start, end, candidate)
	}
	return prepared, nil
}

func smallerPartitionEncoding(left, right partitionEncoding) partitionEncoding {
	leftBytes := left.order*6 + int((left.bitCost+7)/8)
	rightBytes := right.order*6 + int((right.bitCost+7)/8)
	if rightBytes < leftBytes {
		return right
	}
	return left
}

func newPrepared(samples []int32, maxK uint8, partitionSize, parts int, adaptive bool) (*Prepared, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty LPC-Rice samples")
	}
	if uint64(len(samples)) > math.MaxUint32 {
		return nil, fmt.Errorf("LPC-Rice input exceeds wire limits")
	}
	if partitionSize <= 0 || partitionSize > math.MaxUint16 {
		return nil, fmt.Errorf("invalid LPC-Rice partition size %d", partitionSize)
	}
	return &Prepared{samples: samples, maxK: maxK, partitionSize: partitionSize, partitions: make([]preparedPartition, 0, parts), size: lpcHeaderSize, adaptiveLayout: adaptive}, nil
}

func (prepared *Prepared) addPartition(start, end int, candidate partitionEncoding) {
	prepared.partitions = append(prepared.partitions, preparedPartition{start: start, end: end, encoding: candidate})
	prepared.size += lpcPartitionHeader + candidate.order*6 + int((candidate.bitCost+7)/8)
}

// Plan returns a detached model plan safe to retain after Encode completes.
func (prepared *Prepared) Plan() *Plan {
	if prepared == nil {
		return nil
	}
	plan := &Plan{partitionSize: prepared.partitionSize, counts: make([]int, len(prepared.partitions)), coefficients: make([][]int16, len(prepared.partitions)), adaptiveLayout: prepared.adaptiveLayout}
	for index, partition := range prepared.partitions {
		plan.counts[index] = partition.end - partition.start
		plan.coefficients[index] = append([]int16(nil), partition.encoding.coefficients...)
	}
	return plan
}

// EncodedSize returns the exact wire payload size.
func (prepared *Prepared) EncodedSize() int {
	if prepared == nil {
		return 0
	}
	return prepared.size
}

// Encode materializes the analyzed LPC-Rice payload.
func (prepared *Prepared) Encode() []byte {
	if prepared == nil {
		return nil
	}
	out := make([]byte, lpcHeaderSize, prepared.size)
	copy(out[:4], lpcRiceMagic)
	out[4], out[5] = lpcRiceVersion, prepared.maxK
	binary.LittleEndian.PutUint16(out[6:8], uint16(prepared.partitionSize))
	binary.LittleEndian.PutUint32(out[8:12], uint32(len(prepared.samples)))
	binary.LittleEndian.PutUint32(out[12:16], uint32(len(prepared.partitions)))

	for _, partition := range prepared.partitions {
		candidate := partition.encoding
		writer := bitWriter{buffer: make([]byte, 0, (candidate.bitCost+7)/8)}
		for _, residual := range candidate.residuals {
			writeRice(&writer, residual, candidate.k)
		}
		bits := writer.bytes()
		var header [lpcPartitionHeader]byte
		binary.LittleEndian.PutUint16(header[0:2], uint16(partition.end-partition.start))
		header[2], header[3] = uint8(candidate.order), candidate.k
		binary.LittleEndian.PutUint32(header[4:8], uint32(candidate.bias))
		binary.LittleEndian.PutUint32(header[8:12], uint32(len(bits)))
		out = append(out, header[:]...)
		for _, coefficient := range candidate.coefficients {
			var encoded [2]byte
			binary.LittleEndian.PutUint16(encoded[:], uint16(coefficient))
			out = append(out, encoded[:]...)
		}
		for _, value := range prepared.samples[partition.start : partition.start+candidate.order] {
			var encoded [4]byte
			binary.LittleEndian.PutUint32(encoded[:], uint32(value))
			out = append(out, encoded[:]...)
		}
		out = append(out, bits...)
	}
	return out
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
	if maxK > 31 || partSize <= 0 || encodedSamples != numSamples || parts <= 0 || parts > (numSamples+lpcRiceSmallPartitionSize-1)/lpcRiceSmallPartitionSize {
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
		var coefficients [12]int16
		for i := 0; i < order; i++ {
			coefficients[i] = int16(binary.LittleEndian.Uint16(payload[offset+i*2 : offset+i*2+2]))
		}
		offset += order * 2
		var history [12]int32
		for i := 0; i < order; i++ {
			history[i] = int32(binary.LittleEndian.Uint32(payload[offset+i*4 : offset+i*4+4]))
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
			lo, hi := max(start-sample, 0), min(end-sample, count)
			for i := lo; i < min(order, hi); i++ {
				out = append(out, history[i])
			}
			reader := bitReader{data: payload[offset : offset+byteLen]}
			nextHistory := 0
			for i := order; i < hi; i++ {
				mapped, err := readRice(&reader, k)
				if err != nil {
					return nil, err
				}
				value := predictHistory(history[:order], nextHistory, bias, coefficients[:order]) + zigZagDecode(mapped)
				if value < math.MinInt32 || value > math.MaxInt32 {
					return nil, fmt.Errorf("LPC-Rice decoded value exceeds int32")
				}
				history[nextHistory] = int32(value)
				nextHistory++
				if nextHistory == order {
					nextHistory = 0
				}
				if i >= lo {
					out = append(out, int32(value))
				}
			}
		}
		offset += byteLen
		sample = partitionEnd
	}
	if offset != len(payload) || sample != numSamples || len(out) != end-start {
		return nil, fmt.Errorf("LPC-Rice payload length or sample count mismatch")
	}
	return out, nil
}

func predictHistory(history []int32, next int, bias int32, coefficients []int16) int64 {
	var sum int64
	position := next - 1
	if position < 0 {
		position = len(history) - 1
	}
	for _, coefficient := range coefficients {
		centered := int64(history[position]) - int64(bias)
		sum += int64(coefficient) * centered
		position--
		if position < 0 {
			position = len(history) - 1
		}
	}
	half := int64(1 << (lpcCoefficientShift - 1))
	if sum >= 0 {
		sum = (sum + half) >> lpcCoefficientShift
	} else {
		sum = -((-sum + half) >> lpcCoefficientShift)
	}
	return int64(bias) + sum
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
	writer.writeZeros(quotient)
	writer.writeBits(1, 1)
	writer.writeBits(value, k)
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

func (writer *bitWriter) writeZeros(count uint64) {
	if writer.used != 0 {
		fill := min(count, uint64(8-writer.used))
		writer.used += uint8(fill)
		count -= fill
		if writer.used == 8 {
			writer.buffer = append(writer.buffer, writer.current)
			writer.current, writer.used = 0, 0
		}
	}
	if bytes := count / 8; bytes > 0 {
		writer.buffer = append(writer.buffer, make([]byte, int(bytes))...)
		count -= bytes * 8
	}
	writer.used += uint8(count)
}

func (writer *bitWriter) writeBits(value uint64, count uint8) {
	for count > 0 {
		bits := min(count, 8-writer.used)
		mask := uint64(1<<bits) - 1
		writer.current |= byte(value&mask) << writer.used
		writer.used += bits
		value >>= bits
		count -= bits
		if writer.used == 8 {
			writer.buffer = append(writer.buffer, writer.current)
			writer.current, writer.used = 0, 0
		}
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
