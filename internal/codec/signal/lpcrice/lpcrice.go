package lpcrice

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"sync"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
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
	if numSamples == 0 && start == 0 && end == 0 {
		return []int16{}, nil
	}
	return decodeRange[int16](payload, numSamples, start, end)
}

// DecodeInt32Range decodes the half-open sample range [start,end).
func DecodeInt32Range(payload []byte, numSamples, start, end int) ([]int32, error) {
	return decodeRange[int32](payload, numSamples, start, end)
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
	cached        []byte
	samples       []int32
	maxK          uint8
	partitionSize int
	partitions    []preparedPartition
	layoutCounts  []int
	size          int
}

// Plan retains the expensive LPC model selection from a prepared chunk. It can
// be applied to a later, similarly shaped chunk while recomputing its bias,
// residuals and Rice parameter from the new samples.
type Plan struct {
	partitionSize int
	counts        []int
	layoutCounts  []int
	coefficients  [][]int16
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
	return prepareWithPlan(samples, 16, plan)
}

// PrepareInt32WithPlan reuses LPC models selected for an earlier stable chunk.
func PrepareInt32WithPlan(samples []int32, plan *Plan) (*Prepared, error) {
	return prepareWithPlan(samples, 31, plan)
}

// PrepareInt16Smallest additionally compares exact costs of adjacent partitions.
// It trades extra LPC analysis for a payload no larger than PrepareInt16.
func PrepareInt16Smallest(samples []int16) (*Prepared, error) {
	values := make([]int32, len(samples))
	for i, value := range samples {
		values[i] = int32(value)
	}
	return preparePartitions(values, 16, true)
}

// PrepareInt32Smallest is the INT24-host counterpart of PrepareInt16Smallest.
func PrepareInt32Smallest(samples []int32) (*Prepared, error) {
	return preparePartitions(samples, 31, true)
}

func prepare(samples []int32, maxK uint8) (*Prepared, error) {
	return preparePartitions(samples, maxK, false)
}

func preparePartitions(samples []int32, maxK uint8, merge bool) (*Prepared, error) {
	ranges := dynamicPartitionRanges(samples)
	prepared, err := newPrepared(samples, maxK, lpcRiceLargePartitionSize, len(ranges))
	if err != nil {
		return nil, err
	}
	prepared.layoutCounts = partitionCounts(ranges)
	var scratch []uint64
	if !merge {
		for _, bounds := range ranges {
			prepared.addPartition(bounds[0], bounds[1], choosePartitionWithScratch(samples[bounds[0]:bounds[1]], maxK, &scratch))
		}
		return prepared, nil
	}
	// Analyze the proposed layout once, retaining the original candidates as
	// a size ceiling. Scratch never aliases a retained partition's residuals.
	parts := make([]preparedPartition, 0, len(ranges))
	for _, bounds := range ranges {
		parts = append(parts, preparedPartition{bounds[0], bounds[1], choosePartitionWithScratch(samples[bounds[0]:bounds[1]], maxK, &scratch)})
	}
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		// One disjoint adjacent-pair pass bounds additional analysis to at most
		// one more pass over the samples; never grow a partition beyond 2048.
		if i+1 < len(parts) && parts[i+1].end-part.start <= lpcRiceLargePartitionSize {
			right := parts[i+1]
			merged := choosePartitionWithScratch(samples[part.start:right.end], maxK, &scratch)
			if partitionBytes(merged) < partitionBytes(part.encoding)+partitionBytes(right.encoding) {
				part.end, part.encoding = right.end, merged
			} else {
				prepared.addPartition(part.start, part.end, part.encoding)
				part = right
			}
			i++
		}
		prepared.addPartition(part.start, part.end, part.encoding)
	}
	return prepared, nil
}

func partitionBytes(candidate partitionEncoding) int {
	return lpcPartitionHeader + candidate.order*6 + int((candidate.bitCost+7)/8)
}

func partitionCounts(ranges [][2]int) []int {
	counts := make([]int, len(ranges))
	for i, bounds := range ranges {
		counts[i] = bounds[1] - bounds[0]
	}
	return counts
}

// PartitionCount returns the proposed dynamic layout size without fitting LPC
// coefficients or computing residuals. Exact-cost merging may reduce this count.
// Both PCM domains share the same proposal rules.
func PartitionCount[T ~int16 | ~int32](samples []T) int {
	var ranges [64][2]int
	return len(partitionRangesInto(samples, ranges[:0]))
}

func dynamicPartitionRanges[T ~int16 | ~int32](samples []T) [][2]int {
	return partitionRangesInto(samples, nil)
}

func partitionRangesInto[T ~int16 | ~int32](samples []T, ranges [][2]int) [][2]int {
	if len(samples) == 0 {
		return nil
	}
	blocks := (len(samples) + lpcRiceSmallPartitionSize - 1) / lpcRiceSmallPartitionSize
	if blocks == 1 {
		return append(ranges, [2]int{0, len(samples)})
	}
	// Common windows need no heap scratch. Both medians share a sort buffer.
	var buf [3 * 64]uint64
	scratch := buf[:]
	if blocks > 64 {
		scratch = make([]uint64, 3*blocks)
	}
	roughness, peaks, ordered := scratch[:blocks], scratch[blocks:2*blocks], scratch[2*blocks:3*blocks]
	var total uint64
	for block := range roughness {
		start := block * lpcRiceSmallPartitionSize
		end := min(start+lpcRiceSmallPartitionSize, len(samples))
		first := max(1, start)
		var sum, peak uint64
		for index := first; index < end; index++ {
			delta := int64(samples[index]) - int64(samples[index-1])
			if delta < 0 {
				delta = -delta
			}
			absolute := uint64(delta)
			sum += absolute
			peak = max(peak, absolute)
		}
		roughness[block], peaks[block] = sum, peak
		total += sum
	}
	copy(ordered, roughness)
	slices.Sort(ordered)
	median := ordered[blocks/2]
	copy(ordered, peaks)
	slices.Sort(ordered)
	medianPeak := ordered[blocks/2]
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

	if cap(ranges) < blocks {
		ranges = make([][2]int, 0, blocks)
	}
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

// Cached INT16 is already selected. Pack each winning partition immediately
// and retain the smaller immutable byte stream instead of widened samples
// and all 64-bit residuals. Scratch never escapes the call.
type cachedBuffers struct {
	model, baseline [lpcRiceLargePartitionSize]uint64
}

var cachedPool = sync.Pool{New: func() any { return new(cachedBuffers) }}

func prepareWithPlan[T int16 | int32](samples []T, maxK uint8, plan *Plan) (*Prepared, error) {
	if plan == nil || plan.partitionSize <= 0 || len(plan.coefficients) == 0 || len(plan.counts) != len(plan.coefficients) {
		return nil, fmt.Errorf("invalid LPC-Rice plan")
	}
	var local [64][2]int
	ranges := partitionRangesInto(samples, local[:0])
	if len(ranges) != len(plan.layoutCounts) {
		return nil, fmt.Errorf("LPC-Rice frame layout drifted")
	}
	for index, bounds := range ranges {
		if bounds[1]-bounds[0] != plan.layoutCounts[index] {
			return nil, fmt.Errorf("LPC-Rice frame layout drifted")
		}
	}
	// Validate drift against the original proposal, then reuse the chosen
	// merged boundaries without repeating coefficient or merge searches.
	if len(plan.counts) > len(ranges) {
		return nil, fmt.Errorf("invalid LPC-Rice cached partition count")
	}
	ranges = ranges[:len(plan.counts)]
	position := 0
	for i, count := range plan.counts {
		if count <= 0 || count > lpcRiceLargePartitionSize || count > len(samples)-position {
			return nil, fmt.Errorf("invalid LPC-Rice cached partition")
		}
		ranges[i] = [2]int{position, position + count}
		position += count
	}
	if position != len(samples) {
		return nil, fmt.Errorf("LPC-Rice frame layout drifted")
	}
	values, is32 := any(samples).([]int32)
	var prepared *Prepared
	var buffers *cachedBuffers
	if is32 {
		var err error
		prepared, err = newPrepared(values, maxK, plan.partitionSize, len(ranges))
		if err != nil {
			return nil, err
		}
	} else {
		if plan.partitionSize > math.MaxUint16 || uint64(len(samples)) > math.MaxUint32 {
			return nil, fmt.Errorf("invalid LPC-Rice cached layout")
		}
		prepared = &Prepared{maxK: maxK, partitionSize: plan.partitionSize, partitions: make([]preparedPartition, 0, len(ranges)), size: lpcHeaderSize}
		prepared.cached = make([]byte, lpcHeaderSize, lpcHeaderSize+len(samples))
		buffers = cachedPool.Get().(*cachedBuffers)
		defer cachedPool.Put(buffers)
	}
	prepared.layoutCounts = append([]int(nil), plan.layoutCounts...)
	var scratch, model []uint64
	var centeredBuffer [lpcRiceLargePartitionSize]int64
	for partition, bounds := range ranges {
		start, end := bounds[0], bounds[1]
		part := samples[start:end]
		coefficients := plan.coefficients[partition]
		if len(coefficients) == 0 || len(coefficients) >= len(part) {
			coefficients = []int16{1 << lpcCoefficientShift}
		}
		bias := partitionMean(part)
		centered := centerSamples(part, bias, centeredBuffer[:])
		if buffers != nil {
			model, scratch = buffers.model[:], buffers.baseline[:]
		}
		candidate := makeCandidateCentered(centered, bias, coefficients, maxK, model)
		// A unity first-order model is already the baseline.
		if len(coefficients) != 1 || coefficients[0] != 1<<lpcCoefficientShift {
			baseline := makeCandidateCentered(centered, bias, []int16{1 << lpcCoefficientShift}, maxK, scratch)
			if baseline.order*6+int((baseline.bitCost+7)/8) < candidate.order*6+int((candidate.bitCost+7)/8) {
				scratch, candidate = candidate.residuals, baseline
			} else {
				scratch = baseline.residuals
			}
		}
		if buffers != nil {
			prepared.cached = appendPartition(prepared.cached, part, candidate)
			candidate.residuals = nil
		}
		prepared.addPartition(start, end, candidate)
	}
	if prepared.cached != nil {
		prepared.writeHeader(prepared.cached, len(samples))
	}
	return prepared, nil
}

func newPrepared(samples []int32, maxK uint8, partitionSize, parts int) (*Prepared, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty LPC-Rice samples")
	}
	if uint64(len(samples)) > math.MaxUint32 {
		return nil, fmt.Errorf("LPC-Rice input exceeds wire limits")
	}
	if partitionSize <= 0 || partitionSize > math.MaxUint16 {
		return nil, fmt.Errorf("invalid LPC-Rice partition size %d", partitionSize)
	}
	return &Prepared{samples: samples, maxK: maxK, partitionSize: partitionSize, partitions: make([]preparedPartition, 0, parts), size: lpcHeaderSize}, nil
}

func (prepared *Prepared) addPartition(start, end int, candidate partitionEncoding) {
	prepared.partitions = append(prepared.partitions, preparedPartition{start: start, end: end, encoding: candidate})
	prepared.size += partitionBytes(candidate)
}

// Plan returns a detached model plan safe to retain after Encode completes.
func (prepared *Prepared) Plan() *Plan {
	if prepared == nil {
		return nil
	}
	plan := &Plan{partitionSize: prepared.partitionSize, layoutCounts: append([]int(nil), prepared.layoutCounts...), counts: make([]int, len(prepared.partitions)), coefficients: make([][]int16, len(prepared.partitions))}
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
	if prepared.cached != nil {
		return slices.Clone(prepared.cached)
	}
	out := make([]byte, lpcHeaderSize, prepared.size)
	prepared.writeHeader(out, len(prepared.samples))
	for _, part := range prepared.partitions {
		out = appendPartition(out, prepared.samples[part.start:part.end], part.encoding)
	}
	return out
}

func (prepared *Prepared) writeHeader(out []byte, n int) {
	copy(out[:4], lpcRiceMagic)
	out[4], out[5] = lpcRiceVersion, prepared.maxK
	binary.LittleEndian.PutUint16(out[6:8], uint16(prepared.partitionSize))
	binary.LittleEndian.PutUint32(out[8:12], uint32(n))
	binary.LittleEndian.PutUint32(out[12:16], uint32(len(prepared.partitions)))
}

func appendPartition[T int16 | int32](out []byte, samples []T, candidate partitionEncoding) []byte {
	size := partitionBytes(candidate)
	base := len(out)
	out = append(out, make([]byte, size)...)
	data := out[base:]
	binary.LittleEndian.PutUint16(data, uint16(len(samples)))
	data[2], data[3] = uint8(candidate.order), candidate.k
	binary.LittleEndian.PutUint32(data[4:], uint32(candidate.bias))
	binary.LittleEndian.PutUint32(data[8:], uint32((candidate.bitCost+7)/8))
	data = data[lpcPartitionHeader:]
	for _, v := range candidate.coefficients {
		binary.LittleEndian.PutUint16(data, uint16(v))
		data = data[2:]
	}
	for _, v := range samples[:candidate.order] {
		binary.LittleEndian.PutUint32(data, uint32(v))
		data = data[4:]
	}
	packRice(data, candidate.residuals, candidate.k)
	return out
}

// Unary zeros and byte padding are already clear. Write the stop bit and
// remainder together, preserving the preceding code in the first byte.
func packRice(dst []byte, values []uint64, k uint8) {
	mask := uint64(1)<<k - 1
	var pos uint64
	for _, v := range values {
		pos += v >> k
		code := ((v&mask)<<1 | 1) << (pos & 7)
		tail := dst[pos>>3:]
		if len(tail) >= 8 {
			binary.LittleEndian.PutUint64(tail, code|uint64(tail[0]))
		} else {
			for j := 0; code != 0; j++ {
				tail[j] |= byte(code)
				code >>= 8
			}
		}
		pos += 1 + uint64(k)
	}
}

func choosePartition(samples []int32, maxK uint8) partitionEncoding {
	var scratch []uint64
	return choosePartitionWithScratch(samples, maxK, &scratch)
}

func choosePartitionWithScratch(samples []int32, maxK uint8, scratch *[]uint64) partitionEncoding {
	bias := partitionMean(samples)
	var centeredBuffer [lpcRiceLargePartitionSize]int64
	centered := centerSamples(samples, bias, centeredBuffer[:])
	best := makeCandidateCentered(centered, bias, []int16{1 << lpcCoefficientShift}, maxK, nil)
	maxOrder := min(lpcOrders[len(lpcOrders)-1], len(samples)-1)
	autocorrelation := partitionAutocorrelationCentered(centered, maxOrder)
	var recursion coefficientRecursion
	for _, order := range lpcOrders[1:] {
		if order >= len(samples) {
			break
		}
		if !recursion.advance(autocorrelation, order) {
			break // A failed recursion prefix also invalidates every higher order.
		}
		coefficients, ok := quantizeCoefficients(recursion.current[:], order)
		if !ok {
			continue // Quantization failure at this order need not invalidate later orders.
		}
		candidate := makeCandidateCentered(centered, bias, coefficients, maxK, *scratch)
		bestBytes := best.order*6 + int((best.bitCost+7)/8)
		candidateBytes := candidate.order*6 + int((candidate.bitCost+7)/8)
		if candidateBytes < bestBytes {
			// Retain only the winner; reuse the displaced residual buffer.
			*scratch, best = best.residuals, candidate
		} else {
			*scratch = candidate.residuals
		}
	}
	return best
}

func makeCandidate(samples []int32, bias int32, coefficients []int16, maxK uint8) partitionEncoding {
	return makeCandidateInto(samples, bias, coefficients, maxK, nil)
}

func makeCandidateInto(samples []int32, bias int32, coefficients []int16, maxK uint8, residuals []uint64) partitionEncoding {
	var buffer [lpcRiceLargePartitionSize]int64
	return makeCandidateCentered(centerSamples(samples, bias, buffer[:]), bias, coefficients, maxK, residuals)
}

func makeCandidateCentered(centered []int64, bias int32, coefficients []int16, maxK uint8, residuals []uint64) partitionEncoding {
	order := len(coefficients)
	count := len(centered) - order
	if cap(residuals) < count {
		residuals = make([]uint64, count)
	} else {
		residuals = residuals[:count]
	}
	fillResiduals(residuals, centered, coefficients)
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

// Both samples and predictors are relative to the same bias. Dispatch once
// per partition so the inner dot products have a constant length.
func fillResiduals(dst []uint64, x []int64, c []int16) {
	switch len(c) {
	case 1:
		for i := range dst {
			_ = x[i+1]
			sum := int64(c[0]) * x[i]
			dst[i] = zigZagEncode(x[i+1] - roundPrediction(sum))
		}
	case 2:
		for i := range dst {
			_ = x[i+2]
			sum := int64(c[0])*x[i+1] +
				int64(c[1])*x[i]
			dst[i] = zigZagEncode(x[i+2] - roundPrediction(sum))
		}
	case 4:
		for i := range dst {
			_ = x[i+4]
			sum := int64(c[0])*x[i+3] +
				int64(c[1])*x[i+2] +
				int64(c[2])*x[i+1] +
				int64(c[3])*x[i]
			dst[i] = zigZagEncode(x[i+4] - roundPrediction(sum))
		}
	case 8:
		for i := range dst {
			_ = x[i+8]
			sum := int64(c[0])*x[i+7] +
				int64(c[1])*x[i+6] +
				int64(c[2])*x[i+5] +
				int64(c[3])*x[i+4] +
				int64(c[4])*x[i+3] +
				int64(c[5])*x[i+2] +
				int64(c[6])*x[i+1] +
				int64(c[7])*x[i]
			dst[i] = zigZagEncode(x[i+8] - roundPrediction(sum))
		}
	case 12:
		for i := range dst {
			_ = x[i+12]
			sum := int64(c[0])*x[i+11] +
				int64(c[1])*x[i+10] +
				int64(c[2])*x[i+9] +
				int64(c[3])*x[i+8] +
				int64(c[4])*x[i+7] +
				int64(c[5])*x[i+6] +
				int64(c[6])*x[i+5] +
				int64(c[7])*x[i+4] +
				int64(c[8])*x[i+3] +
				int64(c[9])*x[i+2] +
				int64(c[10])*x[i+1] +
				int64(c[11])*x[i]
			dst[i] = zigZagEncode(x[i+12] - roundPrediction(sum))
		}
	default:
		for i := range dst {
			j := i + len(c)
			dst[i] = zigZagEncode(x[j] - predictCentered(x, j, 0, c))
		}
	}
}

// Arithmetic right shift rounds down. Subtract one for negative sums
// so ties round away from zero, matching the decoder.
func roundPrediction(sum int64) int64 {
	return (sum + (1 << (lpcCoefficientShift - 1)) + (sum >> 63)) >> lpcCoefficientShift
}

func partitionMean[T int16 | int32](samples []T) int32 {
	var sum int64
	for _, value := range samples {
		sum += int64(value)
	}
	return int32(sum / int64(len(samples)))
}

// partitionAutocorrelation computes every lag once so evaluating multiple LPC
// orders does not repeatedly scan the same partition.
func centerSamples[T int16 | int32](samples []T, bias int32, buffer []int64) []int64 {
	if len(buffer) < len(samples) {
		buffer = make([]int64, len(samples))
	}
	centered := buffer[:len(samples)]
	for i, value := range samples {
		centered[i] = int64(value) - int64(bias)
	}
	return centered
}

func partitionAutocorrelation(samples []int32, bias int32, maxOrder int) []float64 {
	var buffer [lpcRiceLargePartitionSize]int64
	return partitionAutocorrelationCentered(centerSamples(samples, bias, buffer[:]), maxOrder)
}

func partitionAutocorrelationCentered(centered []int64, maxOrder int) []float64 {
	var buffer [lpcRiceLargePartitionSize]float64
	values := buffer[:min(len(centered), len(buffer))]
	if len(centered) > len(buffer) {
		values = make([]float64, len(centered))
	}
	for i, value := range centered {
		values[i] = float64(value)
	}
	r := make([]float64, maxOrder+1)
	addAutocorrelation(r, values)
	return r
}

// coefficientRecursion preserves each completed prefix so successive target
// orders share the same Levinson-Durbin steps and floating-point operation order.
type coefficientRecursion struct {
	current, next [13]float64
	order         int
	errorPower    float64
}

func (recursion *coefficientRecursion) advance(r []float64, order int) bool {
	if r[0] <= 0 || math.IsInf(r[0], 0) {
		return false
	}
	if recursion.order == 0 {
		recursion.current[0] = 1
		recursion.errorPower = r[0]
	}
	for i := recursion.order + 1; i <= order; i++ {
		reflection := r[i]
		for j := 1; j < i; j++ {
			reflection -= recursion.current[j] * r[i-j]
		}
		reflection /= recursion.errorPower
		if math.IsNaN(reflection) || math.IsInf(reflection, 0) || math.Abs(reflection) >= 0.9999 {
			return false
		}
		copy(recursion.next[:], recursion.current[:])
		for j := 1; j < i; j++ {
			recursion.next[j] = recursion.current[j] - reflection*recursion.current[i-j]
		}
		recursion.next[i] = reflection
		recursion.current, recursion.next = recursion.next, recursion.current
		recursion.errorPower *= 1 - reflection*reflection
		if recursion.errorPower <= r[0]*1e-12 {
			return false
		}
		recursion.order = i
	}
	return true
}

func estimateCoefficients(r []float64, order int) ([]int16, bool) {
	var recursion coefficientRecursion
	if !recursion.advance(r, order) {
		return nil, false
	}
	return quantizeCoefficients(recursion.current[:], order)
}

func quantizeCoefficients(a []float64, order int) ([]int16, bool) {
	return quantizeInto(a, make([]int16, order))
}

func quantizeInto(a []float64, coefficients []int16) ([]int16, bool) {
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

func predictCentered(centered []int64, index int, bias int32, coefficients []int16) int64 {
	h := centered[index-len(coefficients) : index]
	var sum int64
	switch len(coefficients) {
	case 1:
		sum = int64(coefficients[0]) * h[0]
	case 2:
		sum = int64(coefficients[0])*h[1] +
			int64(coefficients[1])*h[0]
	case 4:
		sum = int64(coefficients[0])*h[3] +
			int64(coefficients[1])*h[2] +
			int64(coefficients[2])*h[1] +
			int64(coefficients[3])*h[0]
	case 8:
		sum = int64(coefficients[0])*h[7] +
			int64(coefficients[1])*h[6] +
			int64(coefficients[2])*h[5] +
			int64(coefficients[3])*h[4] +
			int64(coefficients[4])*h[3] +
			int64(coefficients[5])*h[2] +
			int64(coefficients[6])*h[1] +
			int64(coefficients[7])*h[0]
	case 12:
		sum = int64(coefficients[0])*h[11] +
			int64(coefficients[1])*h[10] +
			int64(coefficients[2])*h[9] +
			int64(coefficients[3])*h[8] +
			int64(coefficients[4])*h[7] +
			int64(coefficients[5])*h[6] +
			int64(coefficients[6])*h[5] +
			int64(coefficients[7])*h[4] +
			int64(coefficients[8])*h[3] +
			int64(coefficients[9])*h[2] +
			int64(coefficients[10])*h[1] +
			int64(coefficients[11])*h[0]
	default:
		for j, c := range coefficients {
			sum += int64(c) * h[len(h)-1-j]
		}
	}
	return int64(bias) + roundPrediction(sum)
}

func decodeRange[T int16 | int32](payload []byte, numSamples, start, end int) ([]T, error) {
	return scan[T](payload, numSamples, start, end, nil, nil)
}

func NewDirectory(data []byte, n int) (segment.Directory, error) {
	var d segment.Directory
	_, err := scan[int32](data, n, 0, 0, nil, &d)
	return d, err
}

func ReadIndexed[T int16 | int32](data []byte, n, start, end int, d segment.Directory) ([]T, error) {
	return scan[T](data, n, start, end, d, nil)
}

func scan[T int16 | int32](payload []byte, numSamples, start, end int, dir segment.Directory, build *segment.Directory) ([]T, error) {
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

	out := make([]T, 0, end-start)
	offset, sample := lpcHeaderSize, 0
	stride := segment.DirectoryStride(parts)
	first := 0
	if len(dir) > 0 {
		if start == end {
			return out, nil
		}
		first = dir.Find(start)
		offset, sample = dir[first].Offset, dir[first].Sample
	}
	for partition := first * stride; partition < parts; partition++ {
		if build != nil && partition%stride == 0 {
			*build = append(*build, segment.Boundary{Sample: sample, Offset: offset})
		}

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
		meta := payload[offset : offset+metadataLen]
		offset += metadataLen
		if byteLen > len(payload)-offset {
			return nil, fmt.Errorf("invalid LPC-Rice partition %d payload", partition)
		}
		partitionEnd := sample + count
		if partitionEnd > numSamples {
			return nil, fmt.Errorf("LPC-Rice has too many samples")
		}
		if partitionEnd > start && sample < end {
			lo, hi := max(start-sample, 0), min(end-sample, count)
			var coefficients [12]int16
			// Mirror the ring so every history window is contiguous.
			// Store the centered value in full precision even for INT16 output.
			var history [24]int64
			for i := 0; i < order; i++ {
				coefficients[i] = int16(binary.LittleEndian.Uint16(meta[i*2:]))
				x := int32(binary.LittleEndian.Uint32(meta[order*2+i*4:]))
				centered := int64(x) - int64(bias)
				history[i], history[i+order] = centered, centered
				if i >= lo && i < hi {
					if int32(T(x)) != x {
						return nil, fmt.Errorf("LPC-Rice decoded value %d exceeds int16", x)
					}
					out = append(out, T(x))
				}
			}
			reader := rice.NewBitReader(payload[offset : offset+byteLen])
			nextHistory := 0
			for i := order; i < hi; i++ {
				mapped, err := reader.ReadCode(k)
				if err != nil {
					return nil, err
				}
				value := predictCentered(history[:], nextHistory+order, bias, coefficients[:order]) + zigZagDecode(mapped)
				if value < math.MinInt32 || value > math.MaxInt32 {
					return nil, fmt.Errorf("LPC-Rice decoded value exceeds int32")
				}
				centered := value - int64(bias)
				history[nextHistory], history[nextHistory+order] = centered, centered
				nextHistory++
				if nextHistory == order {
					nextHistory = 0
				}
				if i >= lo {
					if int64(T(value)) != value {
						return nil, fmt.Errorf("LPC-Rice decoded value %d exceeds int16", value)
					}
					out = append(out, T(value))
				}
			}
		}
		offset += byteLen
		sample = partitionEnd
		if len(dir) > 0 && sample >= end {
			return out, nil
		}
	}
	if offset != len(payload) || sample != numSamples || len(out) != end-start {
		return nil, fmt.Errorf("LPC-Rice payload length or sample count mismatch")
	}
	return out, nil
}

func chooseKAndBitCost(values []uint64, maxK uint8) (uint8, uint64) {
	k, cost := rice.PartitionCost(values, maxK, ^uint64(0))
	if cost == ^uint64(0) {
		return 0, cost
	}
	return k, cost
}

func zigZagEncode(value int64) uint64 { return uint64(value<<1) ^ uint64(value>>63) }
func zigZagDecode(value uint64) int64 { return int64(value>>1) ^ -int64(value&1) }
