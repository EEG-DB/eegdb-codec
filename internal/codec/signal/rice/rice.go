package rice

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

const predictiveRiceMagic = "ERCE"
const predictiveRiceVersion = 2

const (
	predictiveRicePartitionSmall  = 256
	predictiveRicePartitionMedium = 512
	predictiveRicePartitionLarge  = 1024
	predictiveRicePartitionStable = 2048
)

const (
	ricePredictPrevious uint8 = iota
	ricePredictLinear
	ricePredictZero
	ricePredictQuadratic
)

func EncodePredictiveRiceInt16(samples []int16) ([]byte, error) {
	values := make([]int32, len(samples))
	for i, v := range samples {
		values[i] = int32(v)
	}
	return encodePredictiveRice(values, 16)
}

// PredictiveRiceInt16Size returns the exact encoded size without materializing
// either candidate partition layout.
func PredictiveRiceInt16Size(samples []int16) (int, error) {
	values := make([]int32, len(samples))
	for i, value := range samples {
		values[i] = int32(value)
	}
	return predictiveRiceSize(values, 16)
}

func DecodePredictiveRiceInt16Range(payload []byte, numSamples, start, end int) ([]int16, error) {
	values, err := decodePredictiveRice(payload, numSamples, start, end)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(values))
	for i, v := range values {
		out[i] = int16(v)
	}
	return out, nil
}

func EncodePredictiveRiceInt32(samples []int32) ([]byte, error) {
	return encodePredictiveRice(samples, 31)
}

// PredictiveRiceInt32Size returns the exact encoded size without materializing
// either candidate partition layout.
func PredictiveRiceInt32Size(samples []int32) (int, error) {
	return predictiveRiceSize(samples, 31)
}

func DecodePredictiveRiceInt32Range(payload []byte, numSamples, start, end int) ([]int32, error) {
	return decodePredictiveRice(payload, numSamples, start, end)
}

// Encoder reuses analysis buffers across independent encoding attempts.
// It is intended for serial candidate searches and is not safe for concurrent use.
// Returned payloads own their storage and remain valid after the next call.
type Encoder struct {
	analyzer riceAnalyzer
	widened  []int32
}

// EncodeIfSmaller emits a payload only when its exact size is below maxBytes.
// A nonpositive limit always emits the payload; nil with no error means that
// the candidate did not improve the limit. Rejected candidates are not encoded.
func (encoder *Encoder) EncodeIfSmaller(samples []int32, maxBytes int) ([]byte, error) {
	return encoder.encodeIfSmaller(samples, 31, maxBytes)
}

// EncodeInt16IfSmaller applies the same byte limit with INT16 predictor parameters.
func (encoder *Encoder) EncodeInt16IfSmaller(samples []int16, maxBytes int) ([]byte, error) {
	if cap(encoder.widened) < len(samples) {
		encoder.widened = make([]int32, len(samples))
	}
	values := encoder.widened[:len(samples)]
	for i, sample := range samples {
		values[i] = int32(sample)
	}
	return encoder.encodeIfSmaller(values, 16, maxBytes)
}

func (encoder *Encoder) encodeIfSmaller(samples []int32, maxK uint8, maxBytes int) ([]byte, error) {
	plan, err := encoder.analyzer.prepareLimited(samples, maxK, maxBytes)
	if err != nil {
		return nil, err
	}
	if plan.size == 0 {
		return nil, nil
	}
	return encodeRicePlan(samples, plan), nil
}

func encodePredictiveRice(samples []int32, maxK uint8) ([]byte, error) {
	var analyzer riceAnalyzer
	plan, err := analyzer.prepare(samples, maxK)
	if err != nil {
		return nil, err
	}
	return encodeRicePlan(samples, plan), nil
}

func (analyzer *riceAnalyzer) prepare(samples []int32, maxK uint8) (riceEncodingPlan, error) {
	return analyzer.prepareLimited(samples, maxK, 0)
}

func (analyzer *riceAnalyzer) prepareLimited(samples []int32, maxK uint8, maxBytes int) (riceEncodingPlan, error) {
	if len(samples) == 0 {
		return riceEncodingPlan{}, fmt.Errorf("empty predictive rice samples")
	}
	if len(samples) > predictiveRicePartitionStable*0xffff {
		return riceEncodingPlan{}, fmt.Errorf("predictive rice input exceeds wire limits")
	}
	partSize := choosePredictiveRicePartitionSize(samples)
	plan := analyzer.analyzeLimited(samples, maxK, partSize, 0, maxBytes)
	if partSize != predictiveRicePartitionStable && len(samples) > partSize {
		stable := analyzer.analyzeLimited(samples, maxK, predictiveRicePartitionStable, 1, maxBytes)
		if stable.size > 0 && (plan.size == 0 || stable.size < plan.size) {
			plan = stable
		}
	}
	if plan.size == 0 && maxBytes <= 0 {
		return riceEncodingPlan{}, fmt.Errorf("predictive rice input exceeds wire limits")
	}
	return plan, nil
}

func predictiveRiceSize(samples []int32, maxK uint8) (int, error) {
	if len(samples) == 0 {
		return 0, fmt.Errorf("empty predictive rice samples")
	}
	partSize := choosePredictiveRicePartitionSize(samples)
	size := predictiveRicePayloadSize(samples, maxK, partSize)
	if partSize != predictiveRicePartitionStable && len(samples) > partSize {
		stableSize := predictiveRicePayloadSize(samples, maxK, predictiveRicePartitionStable)
		if stableSize > 0 && (size == 0 || stableSize < size) {
			size = stableSize
		}
	}
	if size == 0 {
		return 0, fmt.Errorf("predictive rice input exceeds wire limits")
	}
	return size, nil
}

func predictiveRicePayloadSize(samples []int32, maxK uint8, partSize int) int {
	if len(samples) == 0 || partSize <= 0 {
		return 0
	}
	parts := (len(samples) + partSize - 1) / partSize
	if parts > 0xffff || partSize > 0xffff {
		return 0
	}
	size := 16 + parts*12
	for start := 0; start < len(samples); start += partSize {
		end := start + partSize
		if end > len(samples) {
			end = len(samples)
		}
		_, _, bits := chooseRicePredictorSize(samples[start:end], maxK)
		size += int((bits + 7) / 8)
	}
	return size
}

// chooseRicePredictorSize uses bounded stack scratch for the supported partition
// sizes so exact size analysis can share the encoder's parameter search.
func chooseRicePredictorSize(samples []int32, maxK uint8) (uint8, uint8, uint64) {
	var scratch [predictiveRicePartitionStable - 1]uint64
	count := maxInt(0, len(samples)-1)
	residuals := scratch[:minInt(count, len(scratch))]
	if count > len(scratch) {
		residuals = make([]uint64, count)
	}
	best := analyzeRicePartition(samples, maxK, residuals)
	return best.predictor, best.k, best.bits
}

// choosePredictiveRicePartitionSize uses a bounded signal probe to balance
// partition overhead against local non-stationarity. Stable signals use larger
// partitions; abrupt or strongly changing signals retain local adaptation.
func choosePredictiveRicePartitionSize(samples []int32) int {
	n := len(samples)
	switch {
	case n <= predictiveRicePartitionSmall:
		return predictiveRicePartitionSmall
	case n <= predictiveRicePartitionMedium:
		return predictiveRicePartitionMedium
	case n <= predictiveRicePartitionLarge:
		return predictiveRicePartitionLarge
	}

	const probeLimit = 4096
	step := 1
	if n > probeLimit {
		step = n / probeLimit
	}
	const buckets = 8
	var bucketSum [buckets]uint64
	var bucketCount [buckets]uint64
	var total uint64
	var count uint64
	var maxDelta uint64
	prev := samples[0]
	for i := step; i < n; i += step {
		delta := int64(samples[i]) - int64(prev)
		if delta < 0 {
			delta = -delta
		}
		u := uint64(delta)
		bucket := i * buckets / n
		if bucket >= buckets {
			bucket = buckets - 1
		}
		bucketSum[bucket] += u
		bucketCount[bucket]++
		total += u
		count++
		if u > maxDelta {
			maxDelta = u
		}
		prev = samples[i]
	}
	if count == 0 || total == 0 {
		return predictiveRicePartitionStable
	}
	mean := total / count
	minBucket := ^uint64(0)
	var maxBucket uint64
	for i := 0; i < buckets; i++ {
		if bucketCount[i] == 0 {
			continue
		}
		avg := bucketSum[i] / bucketCount[i]
		if avg < minBucket {
			minBucket = avg
		}
		if avg > maxBucket {
			maxBucket = avg
		}
	}
	if minBucket == ^uint64(0) {
		minBucket = 0
	}
	if maxDelta > 64*(mean+1) || maxBucket > 4*(minBucket+1) {
		return predictiveRicePartitionMedium
	}
	if maxBucket > 2*(minBucket+1) {
		return predictiveRicePartitionLarge
	}
	return predictiveRicePartitionStable
}

// riceEncodingPlan retains exact predictor, parameter, and size analysis so
// candidate layouts can be compared before materializing the winning payload.
type riceEncodingPlan struct {
	partSize   int
	size       int
	partitions []ricePartitionPlan
}

type ricePartitionPlan struct {
	predictor uint8
	k         uint8
	bits      uint64
}

type riceAnalyzer struct {
	residuals []uint64
	layouts   [2][]ricePartitionPlan
}

func (analyzer *riceAnalyzer) analyze(samples []int32, maxK uint8, partSize, slot int) riceEncodingPlan {
	return analyzer.analyzeLimited(samples, maxK, partSize, slot, 0)
}

func (analyzer *riceAnalyzer) analyzeLimited(samples []int32, maxK uint8, partSize, slot, maxBytes int) riceEncodingPlan {
	if len(samples) == 0 || partSize <= 0 || partSize > 0xffff {
		return riceEncodingPlan{}
	}
	parts := (len(samples) + partSize - 1) / partSize
	if parts > 0xffff {
		return riceEncodingPlan{}
	}
	if cap(analyzer.layouts[slot]) < parts {
		analyzer.layouts[slot] = make([]ricePartitionPlan, 0, parts)
	}
	plan := riceEncodingPlan{partSize: partSize, size: 16 + parts*12, partitions: analyzer.layouts[slot][:0]}
	// Reuse one residual buffer across all predictors and partitions.
	residualCount := minInt(len(samples), partSize) - 1
	if cap(analyzer.residuals) < residualCount {
		analyzer.residuals = make([]uint64, residualCount)
	}
	residuals := analyzer.residuals[:residualCount]
	for start := 0; start < len(samples); start += partSize {
		part := samples[start:minInt(start+partSize, len(samples))]
		buffer := residuals[:len(part)-1]
		var best ricePartitionPlan
		if maxBytes > 0 {
			if plan.size >= maxBytes {
				return riceEncodingPlan{}
			}
			var competitive bool
			budget := uint64(maxBytes - 1 - plan.size)
			maxBits := ^uint64(0)
			if budget <= maxBits/8 {
				maxBits = budget * 8
			}
			best, competitive = analyzeRicePartitionLimited(part, maxK, buffer, maxBits)
			if !competitive {
				return riceEncodingPlan{}
			}
		} else {
			best = analyzeRicePartition(part, maxK, buffer)
		}
		plan.partitions = append(plan.partitions, best)
		plan.size += int((best.bits + 7) / 8)
	}
	analyzer.layouts[slot] = plan.partitions
	return plan
}

// analyzeRicePartition preserves predictor and parameter tie-breaking for both
// size-only analysis and payload generation.
func analyzeRicePartition(samples []int32, maxK uint8, residuals []uint64) ricePartitionPlan {
	best := ricePartitionPlan{bits: ^uint64(0)}
	for _, predictor := range []uint8{ricePredictPrevious, ricePredictLinear, ricePredictQuadratic, ricePredictZero} {
		for i := 1; i < len(samples); i++ {
			residuals[i-1] = zigZagEncode64(int64(samples[i]) - ricePrediction(samples, i, predictor))
		}
		k := chooseRiceK(residuals, maxK)
		cost := riceEncodedBitCost(residuals, k)
		if cost < best.bits {
			best = ricePartitionPlan{predictor: predictor, k: k, bits: cost}
		}
	}
	return best
}

// Every residual v costs at least bits.Len64(v)+1 Rice bits, even if
// each residual could choose its own k. Unvisited residuals cost at least one
// bit each. This lower bound can reject predictors without a parameter search.
func analyzeRicePartitionLimited(samples []int32, maxK uint8, residuals []uint64, maxBits uint64) (ricePartitionPlan, bool) {
	best := ricePartitionPlan{bits: ^uint64(0)}
	for _, predictor := range []uint8{ricePredictPrevious, ricePredictLinear, ricePredictQuadratic, ricePredictZero} {
		lower := uint64(len(residuals))
		for i := 1; i < len(samples) && lower <= maxBits; i++ {
			value := zigZagEncode64(int64(samples[i]) - ricePrediction(samples, i, predictor))
			residuals[i-1] = value
			lower += uint64(bits.Len64(value))
		}
		if lower > maxBits {
			continue
		}
		k := chooseRiceK(residuals, maxK)
		cost := riceEncodedBitCost(residuals, k)
		if cost < best.bits {
			best = ricePartitionPlan{predictor: predictor, k: k, bits: cost}
		}
	}
	return best, best.bits <= maxBits
}

// encodeAdaptivePredictiveRice makes independently decodable partitions.
func encodeAdaptivePredictiveRice(samples []int32, maxK uint8, partSize int) []byte {
	var analyzer riceAnalyzer
	plan := analyzer.analyze(samples, maxK, partSize, 0)
	if plan.size == 0 {
		return nil
	}
	return encodeRicePlan(samples, plan)
}

func encodeRicePlan(samples []int32, plan riceEncodingPlan) []byte {
	out := make([]byte, 16, plan.size)
	copy(out[:4], predictiveRiceMagic)
	out[4] = predictiveRiceVersion
	binary.LittleEndian.PutUint16(out[12:14], uint16(plan.partSize))
	binary.LittleEndian.PutUint16(out[14:16], uint16(len(plan.partitions)))
	for index, partition := range plan.partitions {
		start := index * plan.partSize
		part := samples[start:minInt(start+plan.partSize, len(samples))]
		byteCount := int((partition.bits + 7) / 8)
		var hdr [12]byte
		binary.LittleEndian.PutUint16(hdr[0:2], uint16(len(part)))
		hdr[2], hdr[3] = partition.predictor, partition.k
		binary.LittleEndian.PutUint32(hdr[4:8], uint32(byteCount))
		binary.LittleEndian.PutUint32(hdr[8:12], uint32(part[0]))
		out = append(out, hdr[:]...)
		// Write directly into the preallocated output, including the partial byte.
		bw := riceBitWriter{buf: out[len(out) : len(out) : len(out)+byteCount]}
		for i := 1; i < len(part); i++ {
			value := zigZagEncode64(int64(part[i]) - ricePrediction(part, i, partition.predictor))
			writeRiceCode(&bw, value, partition.k)
		}
		out = out[:len(out)+len(bw.bytes())]
	}
	return out
}

func ricePrediction(samples []int32, i int, predictor uint8) int64 {
	switch predictor {
	case ricePredictPrevious:
		return int64(samples[i-1])
	case ricePredictLinear:
		if i > 1 {
			return 2*int64(samples[i-1]) - int64(samples[i-2])
		}
		return int64(samples[i-1])
	case ricePredictZero:
		return 0
	case ricePredictQuadratic:
		if i > 2 {
			return 3*int64(samples[i-1]) - 3*int64(samples[i-2]) + int64(samples[i-3])
		}
		if i > 1 {
			return 2*int64(samples[i-1]) - int64(samples[i-2])
		}
		return int64(samples[i-1])
	default:
		return 0
	}
}

func riceEncodedBitCost(values []uint64, k uint8) uint64 {
	var bits uint64
	for _, v := range values {
		bits += (v >> k) + 1 + uint64(k)
	}
	return bits
}

func decodePredictiveRice(payload []byte, numSamples, start, end int) ([]int32, error) {
	if start < 0 || end > numSamples || start > end {
		return nil, fmt.Errorf("invalid sample range [%d:%d) for %d samples", start, end, numSamples)
	}
	if numSamples == 0 {
		return nil, nil
	}
	if len(payload) < 16 || string(payload[:4]) != predictiveRiceMagic {
		return nil, fmt.Errorf("invalid predictive rice payload")
	}
	if payload[4] != predictiveRiceVersion {
		return nil, fmt.Errorf("unsupported predictive rice version: %d", payload[4])
	}
	return decodeAdaptivePredictiveRice(payload, numSamples, start, end)
}

func decodeAdaptivePredictiveRice(payload []byte, numSamples, start, end int) ([]int32, error) {
	if len(payload) < 16 {
		return nil, fmt.Errorf("adaptive predictive rice payload too short")
	}
	partSize := int(binary.LittleEndian.Uint16(payload[12:14]))
	parts := int(binary.LittleEndian.Uint16(payload[14:16]))
	if partSize <= 0 || parts <= 0 {
		return nil, fmt.Errorf("invalid adaptive predictive rice header")
	}
	out := make([]int32, 0, end-start)
	sample, off := 0, 16
	for p := 0; p < parts; p++ {
		if off+12 > len(payload) {
			return nil, fmt.Errorf("adaptive predictive rice partition header truncated")
		}
		count := int(binary.LittleEndian.Uint16(payload[off : off+2]))
		predictor, k := payload[off+2], payload[off+3]
		byteLen := int(binary.LittleEndian.Uint32(payload[off+4 : off+8]))
		first := int32(binary.LittleEndian.Uint32(payload[off+8 : off+12]))
		off += 12
		if count <= 0 || count > partSize || predictor > ricePredictQuadratic || k > 31 || off+byteLen > len(payload) {
			return nil, fmt.Errorf("invalid adaptive predictive rice partition %d", p)
		}
		partEnd := sample + count
		if partEnd > numSamples {
			return nil, fmt.Errorf("adaptive predictive rice has too many samples")
		}
		if partEnd > start && sample < end {
			values := make([]int32, count)
			values[0] = first
			br := riceBitReader{data: payload[off : off+byteLen]}
			for i := 1; i < count; i++ {
				mapped, err := readRiceCode(&br, k)
				if err != nil {
					return nil, err
				}
				values[i] = int32(ricePrediction(values, i, predictor) + zigZagDecode64(mapped))
			}
			lo, hi := maxInt(start-sample, 0), minInt(end-sample, count)
			out = append(out, values[lo:hi]...)
		}
		off += byteLen
		sample = partEnd
	}
	if sample != numSamples || len(out) != end-start {
		return nil, fmt.Errorf("adaptive predictive rice sample count mismatch")
	}
	return out, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func chooseRiceK(values []uint64, maxK uint8) uint8 {
	// C(k) = sum(v >> k) + n*(k+1). Its forward difference is
	// n - sum((v >> k) - (v >> (k+1))), which is nondecreasing.
	// Find the first nonnegative difference, preserving the lowest-k tie break.
	low, high := uint8(0), maxK
	for low < high {
		mid := low + (high-low)/2
		remaining := uint64(len(values))
		decreasing := false
		for _, value := range values {
			saving := (value >> mid) - (value >> (mid + 1))
			if saving > remaining {
				decreasing = true
				break
			}
			remaining -= saving
		}
		if decreasing {
			low = mid + 1
		} else {
			high = mid
		}
	}
	return low
}

func writeRiceCode(bw *riceBitWriter, v uint64, k uint8) {
	bw.writeZeros(v >> k)
	// The stop bit and low-k remainder are contiguous in the LSB-first stream.
	mask := (uint64(1) << k) - 1
	bw.writeBits(((v&mask)<<1)|1, k+1)
}

func readRiceCode(br *riceBitReader, k uint8) (uint64, error) {
	q := uint64(0)
	for {
		b, err := br.readBit()
		if err != nil {
			return 0, err
		}
		if b {
			break
		}
		q++
	}
	rem := uint64(0)
	for i := uint8(0); i < k; i++ {
		b, err := br.readBit()
		if err != nil {
			return 0, err
		}
		if b {
			rem |= uint64(1) << i
		}
	}
	return (q << k) | rem, nil
}

func zigZagEncode64(v int64) uint64 {
	return uint64(v<<1) ^ uint64(v>>63)
}

func zigZagDecode64(v uint64) int64 {
	return int64(v>>1) ^ -int64(v&1)
}

type riceBitWriter struct {
	buf []byte
	cur byte
	n   uint8
}

func (w *riceBitWriter) writeZeros(count uint64) {
	remaining := uint64(8 - w.n)
	if count < remaining {
		w.n += uint8(count)
		return
	}
	count -= remaining
	w.buf = append(w.buf, w.cur)
	w.cur = 0
	w.buf = append(w.buf, make([]byte, int(count/8))...)
	w.n = uint8(count % 8)
}

func (w *riceBitWriter) writeBits(value uint64, count uint8) {
	value &= (uint64(1) << count) - 1
	for count > 0 {
		w.cur |= byte(value << w.n)
		remaining := 8 - w.n
		if count < remaining {
			w.n += count
			return
		}
		w.buf = append(w.buf, w.cur)
		w.cur, w.n = 0, 0
		value >>= remaining
		count -= remaining
	}
}

func (w *riceBitWriter) bytes() []byte {
	if w.n == 0 {
		return w.buf
	}
	return append(w.buf, w.cur)
}

type riceBitReader struct {
	data []byte
	pos  int
	n    uint8
}

func (r *riceBitReader) readBit() (bool, error) {
	if r.pos >= len(r.data) {
		return false, fmt.Errorf("predictive rice bitstream truncated")
	}
	b := (r.data[r.pos] & (1 << r.n)) != 0
	r.n++
	if r.n == 8 {
		r.pos++
		r.n = 0
	}
	return b, nil
}
