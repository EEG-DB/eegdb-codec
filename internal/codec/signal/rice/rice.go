package rice

import (
	"encoding/binary"
	"fmt"
	"math/bits"
	"sync"

	"github.com/EEG-DB/eegdb-codec/internal/codec/simd"
)

const predictiveRiceMagic = "ERCE"
const predictiveRiceVersion = 3

const riceHeaderSize = 9

// Partition metadata is parameter byte, ZigZag first value, then payload length.
func ricePartitionHeaderSize(first int32, payloadBytes int) int {
	return 1 + riceUvarintSize(zigZagEncode64(int64(first))) + riceUvarintSize(uint64(payloadBytes))
}

func riceUvarintSize(value uint64) int { return max(1, (bits.Len64(value)+6)/7) }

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

const maxPooledSamples = 16384

// The encoded payload owns its bytes. Only temporary analysis buffers are
// shared between calls, and large windows never enter the pool.
var encoderPool = sync.Pool{New: func() any { return new(Encoder) }}

func borrowEncoder(n int) *Encoder {
	if n > maxPooledSamples {
		return new(Encoder)
	}
	return encoderPool.Get().(*Encoder)
}

func releaseEncoder(e *Encoder, n int) {
	if n <= maxPooledSamples {
		encoderPool.Put(e)
	}
}

func EncodePredictiveRiceInt16(samples []int16) ([]byte, error) {
	e := borrowEncoder(len(samples))
	defer releaseEncoder(e, len(samples))
	return e.EncodeInt16IfSmaller(samples, 0)
}

// PredictiveRiceInt16Size returns the exact encoded size without materializing
// either candidate partition layout.
func PredictiveRiceInt16Size(samples []int16) (int, error) {
	e := borrowEncoder(len(samples))
	defer releaseEncoder(e, len(samples))
	return predictiveRiceSize(e.widen(samples), 16)
}

func DecodePredictiveRiceInt16Range(payload []byte, numSamples, start, end int) ([]int16, error) {
	return decodePredictiveRice[int16](nil, payload, numSamples, start, end)
}

func EncodePredictiveRiceInt32(samples []int32) ([]byte, error) {
	e := borrowEncoder(len(samples))
	defer releaseEncoder(e, len(samples))
	return e.EncodeIfSmaller(samples, 0)
}

// PredictiveRiceInt32Size returns the exact encoded size without materializing
// either candidate partition layout.
func PredictiveRiceInt32Size(samples []int32) (int, error) {
	return predictiveRiceSize(samples, 31)
}

func DecodePredictiveRiceInt32Range(payload []byte, numSamples, start, end int) ([]int32, error) {
	return decodePredictiveRice[int32](nil, payload, numSamples, start, end)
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
	return encoder.encodeIfSmaller(encoder.widen(samples), 16, maxBytes)
}

func (encoder *Encoder) widen(samples []int16) []int32 {
	if cap(encoder.widened) < len(samples) {
		encoder.widened = make([]int32, len(samples))
	}
	values := encoder.widened[:len(samples)]
	for i, sample := range samples {
		values[i] = int32(sample)
	}
	return values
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
		// A tie retains the first layout. Bound the second search by its
		// actual size, even if the caller supplied no upper bound.
		if plan.size > 0 {
			maxBytes = plan.size
		}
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
	size := riceHeaderSize
	for start := 0; start < len(samples); start += partSize {
		end := start + partSize
		if end > len(samples) {
			end = len(samples)
		}
		_, _, bits := chooseRicePredictorSize(samples[start:end], maxK)
		size += int((bits+7)/8) + ricePartitionHeaderSize(samples[start], int((bits+7)/8))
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
	plan := riceEncodingPlan{partSize: partSize, size: riceHeaderSize, partitions: analyzer.layouts[slot][:0]}
	for start := 0; start < len(samples); start += partSize {
		plan.size += ricePartitionHeaderSize(samples[start], 0)
	}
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
		byteCount := int((best.bits + 7) / 8)
		plan.size += byteCount + riceUvarintSize(uint64(byteCount)) - 1
		if maxBytes > 0 && plan.size >= maxBytes {
			return riceEncodingPlan{}
		}
	}
	analyzer.layouts[slot] = plan.partitions
	return plan
}

// analyzeRicePartition preserves predictor and parameter tie-breaking for both
// size-only analysis and payload generation.
func analyzeRicePartition(samples []int32, maxK uint8, residuals []uint64) ricePartitionPlan {
	best, _ := analyzeRicePartitionLimited(samples, maxK, residuals, ^uint64(0))
	return best
}

// Every residual costs at least bits.Len64(v)+1 bits. Tighten the bound
// after each predictor, so losing predictors skip their exact parameter search.
func analyzeRicePartitionLimited(samples []int32, maxK uint8, residuals []uint64, maxBits uint64) (ricePartitionPlan, bool) {
	best := ricePartitionPlan{bits: ^uint64(0)}
	for _, predictor := range []uint8{ricePredictPrevious, ricePredictLinear, ricePredictQuadratic, ricePredictZero} {
		limit := maxBits
		if best.bits != ^uint64(0) {
			if best.bits == 0 {
				break
			}
			limit = min(limit, best.bits-1)
		}
		sum, ok := fillRiceResiduals(samples, predictor, residuals, limit)
		if !ok {
			continue
		}
		k, cost := partitionCostFromSum(residuals, sum, maxK, limit)
		if cost < best.bits {
			best = ricePartitionPlan{predictor: predictor, k: k, bits: cost}
		}
	}
	// The dense lower bound does not apply to zero runs. In particular an
	// exact predictor can still win when the remaining budget is zero.
	if len(samples) >= 32 && best.bits != 0 {
		best = considerSparse(samples, best, maxBits)
	}
	return best, best.bits <= maxBits
}

// Keep predictor dispatch outside the sample loop. Initial conditions match
// ricePrediction, including the lower-order warmup for linear and quadratic.
func fillRiceResiduals(samples []int32, predictor uint8, residuals []uint64, limit uint64) (uint64, bool) {
	// A third difference of int32 samples needs at most 35 ZigZag bits.
	// Even the largest wire partition (65535 samples) fits a uint64 sum.
	var sum uint64
	lower := uint64(len(residuals))
	if lower > limit {
		return 0, false
	}
	if len(samples) < 2 {
		return sum, true
	}
	previous := int64(samples[0])
	var delta, second int64
	switch predictor {
	case ricePredictPrevious:
		// The vector pass computes the entire partition. The sum-based bound
		// and final bit count in partitionCostFromSum still enforce the budget.
		if total, ok := simd.PredictPrevious(samples, residuals); ok {
			return total, true
		}
		for i := 1; i < len(samples); i++ {
			value := int64(samples[i])
			residual := zigZagEncode64(value - previous)
			residuals[i-1] = residual
			sum += residual
			lower += uint64(bits.Len64(residual))
			if lower > limit {
				return 0, false
			}
			previous = value
		}
	case ricePredictLinear:
		if total, ok := simd.PredictHigher(samples, residuals, false); ok {
			return total, true
		}
		for i := 1; i < len(samples); i++ {
			value := int64(samples[i])
			nextDelta := value - previous
			residual := zigZagEncode64(nextDelta - delta)
			residuals[i-1] = residual
			sum += residual
			lower += uint64(bits.Len64(residual))
			if lower > limit {
				return 0, false
			}
			previous, delta = value, nextDelta
		}
	case ricePredictQuadratic:
		if total, ok := simd.PredictHigher(samples, residuals, true); ok {
			return total, true
		}
		for i := 1; i < len(samples); i++ {
			value := int64(samples[i])
			nextDelta := value - previous
			nextSecond := nextDelta - delta
			residual := zigZagEncode64(nextSecond - second)
			residuals[i-1] = residual
			sum += residual
			lower += uint64(bits.Len64(residual))
			if lower > limit {
				return 0, false
			}
			previous, delta, second = value, nextDelta, nextSecond
			if i == 1 {
				second = 0
			}
		}
	case ricePredictZero:
		for i := 1; i < len(samples); i++ {
			value := int64(samples[i])
			residual := zigZagEncode64(value)
			residuals[i-1] = residual
			sum += residual
			lower += uint64(bits.Len64(residual))
			if lower > limit {
				return 0, false
			}
		}
	}
	return sum, true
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
	return writeRicePlan(make([]byte, riceHeaderSize, plan.size), samples, plan)
}

// out reserves plan.size zeroed bytes with the header already in its length.
func writeRicePlan(out []byte, samples []int32, plan riceEncodingPlan) []byte {
	copy(out[:4], predictiveRiceMagic)
	out[4] = predictiveRiceVersion
	binary.LittleEndian.PutUint16(out[5:7], uint16(plan.partSize))
	binary.LittleEndian.PutUint16(out[7:9], uint16(len(plan.partitions)))
	for index, partition := range plan.partitions {
		start := index * plan.partSize
		part := samples[start:minInt(start+plan.partSize, len(samples))]
		byteCount := int((partition.bits + 7) / 8)
		out = append(out, partition.predictor|partition.k<<2)
		out = binary.AppendUvarint(out, zigZagEncode64(int64(part[0])))
		out = binary.AppendUvarint(out, uint64(byteCount))
		// The exact size is known. Unary zeros are already present in out.
		dst := out[len(out) : len(out)+byteCount]
		if partition.k == sparseK {
			if len(dst) > 0 {
				sparseCodes(dst, part, partition.predictor, uint64(len(dst)))
			}
		} else {
			writePartition(dst, part, partition.predictor, partition.k)
		}
		out = out[:len(out)+byteCount]
	}
	return out
}

func writePartition(dst []byte, part []int32, predictor, k uint8) {
	mask := uint64(1)<<k - 1
	var pos uint64
	for i := 1; i < len(part); i++ {
		v := zigZagEncode64(int64(part[i]) - ricePrediction(part, i, predictor))
		pos += v >> k
		// Stop bit plus at most 31 remainder bits and 7 bits of alignment.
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
		pos += uint64(k) + 1
	}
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
		q, base := v>>k, 1+uint64(k)
		if ^uint64(0)-bits < base || ^uint64(0)-bits-base < q {
			return ^uint64(0)
		}
		bits += q + base
	}
	return bits
}

// DecodeRangeInto decodes an embedded signed PCM stream into the caller's
// frame buffer. The output aliases dst when it has sufficient capacity.
func DecodeRangeInto[T int16 | int32](dst []T, payload []byte, numSamples, start, end int) ([]T, error) {
	return decodePredictiveRice(dst, payload, numSamples, start, end)
}

// DecodeInt32RangeInto overwrites dst, allocating only if it is too small.
// The returned slice may alias dst. On error its contents are unspecified.
func DecodeInt32RangeInto(dst []int32, payload []byte, numSamples, start, end int) ([]int32, error) {
	return decodePredictiveRice(dst, payload, numSamples, start, end)
}

func decodePredictiveRice[T int16 | int32](dst []T, payload []byte, numSamples, start, end int) ([]T, error) {
	if start < 0 || end > numSamples || start > end {
		return nil, fmt.Errorf("invalid sample range [%d:%d) for %d samples", start, end, numSamples)
	}
	if numSamples == 0 {
		return nil, nil
	}
	partSize, parts, err := partitionHeader(payload, numSamples)
	if err != nil {
		return nil, err
	}
	return decodePartitions(dst, payload, numSamples, start, end, partSize, 0, parts, riceHeaderSize)
}

func partitionHeader(payload []byte, numSamples int) (int, int, error) {
	if len(payload) < riceHeaderSize || string(payload[:4]) != predictiveRiceMagic {
		return 0, 0, fmt.Errorf("invalid predictive rice payload")
	}
	if payload[4] != predictiveRiceVersion {
		return 0, 0, fmt.Errorf("unsupported predictive rice version: %d", payload[4])
	}

	partSize := int(binary.LittleEndian.Uint16(payload[5:7]))
	parts := int(binary.LittleEndian.Uint16(payload[7:9]))
	if partSize <= 0 || parts <= 0 || numSamples <= 0 || parts != (numSamples-1)/partSize+1 {
		return 0, 0, fmt.Errorf("invalid adaptive predictive rice header")
	}
	if parts > (len(payload)-riceHeaderSize)/3 {
		return 0, 0, fmt.Errorf("truncated Rice directory")
	}
	return partSize, parts, nil
}

func partitionAt(payload []byte, off, p int) (int, int, int32, byte, byte, error) {
	if off >= len(payload) {
		return 0, 0, 0, 0, 0, fmt.Errorf("adaptive predictive rice partition header truncated")
	}

	predictor, k := payload[off]&3, payload[off]>>2
	off++
	mappedFirst, used := binary.Uvarint(payload[off:])
	if used <= 0 || mappedFirst > uint64(^uint32(0)) {
		return 0, 0, 0, 0, 0, fmt.Errorf("invalid Rice first value")
	}
	off += used
	first := int32(zigZagDecode64(mappedFirst))
	encodedBytes, used := binary.Uvarint(payload[off:])
	if used <= 0 {
		return 0, 0, 0, 0, 0, fmt.Errorf("invalid Rice payload length")
	}
	off += used
	if (k > 31 && k != sparseK) || encodedBytes > uint64(len(payload)-off) {
		return 0, 0, 0, 0, 0, fmt.Errorf("invalid adaptive predictive rice partition %d", p)
	}
	byteLen := int(encodedBytes)
	return off, byteLen, first, predictor, k, nil
}

func decodePartitions[T int16 | int32](dst []T, payload []byte, numSamples, start, end, partSize, begin, parts, off int) ([]T, error) {
	out := dst[:0]
	if cap(out) < end-start || out == nil {
		out = make([]T, 0, end-start)
	}
	sample := begin * partSize
	for p := begin; p < parts; p++ {
		count := min(partSize, numSamples-sample)
		pos, byteLen, first, predictor, k, err := partitionAt(payload, off, p)
		if err != nil {
			return nil, err
		}
		off = pos
		partEnd := sample + count
		if partEnd > numSamples {
			return nil, fmt.Errorf("adaptive predictive rice has too many samples")
		}
		if k == sparseK {
			if partEnd > start && sample < end {
				var err error
				out, err = decodeSparse(out, payload[off:off+byteLen], first, predictor, count, max(0, start-sample), min(count, end-sample))
				if err != nil {
					return nil, err
				}
			}
		} else if partEnd > start && sample < end {
			// Keep prediction history at full precision even for INT16 output.
			// Consume the entire partition to detect truncation after the range.
			if int32(T(first)) != first {
				return nil, fmt.Errorf("Rice seed outside sample range")
			}
			prev, older, oldest := int64(first), int64(first), int64(first)
			if sample >= start {
				out = append(out, T(first))
			}
			br := BitReader{data: payload[off : off+byteLen]}
			for i := 1; i < count; i++ {
				mapped, err := br.ReadCode(k)
				if err != nil {
					return nil, err
				}
				prediction := prev
				switch predictor {
				case ricePredictZero:
					prediction = 0
				case ricePredictLinear:
					prediction = 2*prev - older
				case ricePredictQuadratic:
					if i <= 2 {
						prediction = 2*prev - older
					} else {
						prediction = 3*(prev-older) + oldest
					}
				}
				value := prediction + zigZagDecode64(mapped)
				if int64(T(value)) != value {
					return nil, fmt.Errorf("Rice prediction outside sample range")
				}
				oldest, older, prev = older, prev, value
				if sample+i >= start && sample+i < end {
					out = append(out, T(value))
				}
			}
			if len(br.data) != 0 || br.n >= 8 || br.word != 0 {
				return nil, fmt.Errorf("invalid Rice padding")
			}
		}
		off += byteLen
		sample = partEnd
	}
	if sample < end || len(out) != end-start || off != len(payload) {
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

// PartitionCost finds the minimum Rice cost for a PCM partition. It may
// return MaxUint64 when the minimum would exceed limit.
// For m=floor(log2(mean)), increasing k saves sum(ceil((v>>k)/2))
// quotient bits at the cost of n extra remainder bits. Below m-1 the
// saving exceeds n, above m it is less than n. Score all three possible
// minima in one pass, preserving the lower-k tie break.
func PartitionCost(values []uint64, maxK uint8, limit uint64) (uint8, uint64) {
	n := uint64(len(values))
	if n == 0 {
		return 0, 0
	}
	var sum uint64
	for _, v := range values {
		if v > ^uint64(0)-64*n-sum {
			k := chooseRiceKBinary(values, maxK)
			return k, riceEncodedBitCost(values, k)
		}
		sum += v
	}
	return partitionCostFromSum(values, sum, maxK, limit)
}

func partitionCostFromSum(values []uint64, sum uint64, maxK uint8, limit uint64) (uint8, uint64) {
	n := uint64(len(values))
	if sum <= n || maxK == 0 {
		return 0, n + sum
	}
	m := min(bits.Len64(sum/n)-1, int(maxK))
	// Each individual shift drops less than one bit of quotient cost.
	// The aggregate bound is minimized at m, including a clamped m.
	if n*uint64(m)+(sum>>m)+1 > limit {
		return 0, ^uint64(0)
	}
	lo := max(0, m-1)
	a, b, c := n*uint64(lo+1), n*uint64(lo+2), n*uint64(lo+3)
	for _, v := range values {
		q := v >> lo
		a += q
		b += q >> 1
		c += q >> 2
	}
	if a <= b {
		return uint8(lo), a
	}
	if b <= c || lo+2 > int(maxK) {
		return uint8(lo + 1), b
	}
	return uint8(lo + 2), c
}

// ReadCode decodes a unary quotient and k low bits from this partition.
func (br *BitReader) ReadCode(k uint8) (uint64, error) {
	// Most unary prefixes and remainders fit in the buffered word.
	zeros := uint8(bits.TrailingZeros64(br.word))
	if zeros < br.n && k < br.n-zeros {
		rem := br.word >> (zeros + 1)
		used := zeros + 1 + k
		br.word >>= used
		br.n -= used
		return uint64(zeros)<<k | rem&((uint64(1)<<k)-1), nil
	}
	return br.readAcrossWords(k)
}

func (br *BitReader) readAcrossWords(k uint8) (uint64, error) {
	var q uint64
	for br.word == 0 {
		q += uint64(br.n)
		if !br.refill() {
			return 0, fmt.Errorf("rice bitstream truncated")
		}
	}
	zeros := uint8(bits.TrailingZeros64(br.word))
	q += uint64(zeros)
	br.word >>= zeros + 1
	br.n -= zeros + 1
	rem := br.word
	if br.n < k {
		low := br.n
		if !br.refill() || br.n < k-low {
			return 0, fmt.Errorf("rice bitstream truncated")
		}
		rem |= br.word << low
		br.word >>= k - low
		br.n -= k - low
	} else {
		br.word >>= k
		br.n -= k
	}
	return q<<k | rem&((uint64(1)<<k)-1), nil
}

func zigZagEncode64(v int64) uint64 {
	return uint64(v<<1) ^ uint64(v>>63)
}

func zigZagDecode64(v uint64) int64 {
	return int64(v>>1) ^ -int64(v&1)
}

// BitReader buffers up to 64 LSB-first bits from one Rice partition.
type BitReader struct {
	data []byte
	word uint64
	n    uint8
}

// NewBitReader starts at the first bit of data.
func NewBitReader(data []byte) BitReader { return BitReader{data: data} }

// refill reads only the remaining bytes of this partition. Unused high
// bits stay zero, so a missing unary stop bit cannot hide in padding.
func (r *BitReader) refill() bool {
	if len(r.data) >= 8 {
		r.word = binary.LittleEndian.Uint64(r.data)
		r.n = 64
		r.data = r.data[8:]
		return true
	}
	r.word, r.n = 0, 0
	for _, b := range r.data {
		r.word |= uint64(b) << r.n
		r.n += 8
	}
	r.data = nil
	return r.n != 0
}

// Competition retains the exact best layout while the analyzer reuses its
// scratch for the next candidate. Only the winner emits a bitstream.
type Competition struct {
	penalty  int
	analyzer riceAnalyzer
	best     riceEncodingPlan
}

func (c *Competition) Reset() { c.best.size, c.penalty = 0, 0 }

func (c *Competition) Consider(samples []int32) (bool, error) {
	return c.ConsiderWithPenalty(samples, 0)
}

// ConsiderWithPenalty prices extra decode work in bytes without changing
// the winning payload or the size passed to the bit writer.
func (c *Competition) ConsiderWithPenalty(samples []int32, penalty int) (bool, error) {
	limit := 0
	if c.best.size != 0 {
		limit = c.best.size + c.penalty - penalty
		if limit <= 0 {
			return false, nil
		}
	}
	plan, err := c.analyzer.prepareLimited(samples, 31, limit)
	if err != nil || plan.size == 0 {
		return false, err
	}
	plan.partitions = append(c.best.partitions[:0], plan.partitions...)
	c.best = plan
	c.penalty = penalty
	return true, nil
}

// Encode receives the same samples as the last successful Consider.
func (c *Competition) Encode(samples []int32) []byte { return encodeRicePlan(samples, c.best) }

// AppendTo emits the winner directly into the enclosing frame. The caller
// supplies the same samples as the last successful Consider.
func (c *Competition) AppendTo(dst []byte, samples []int32) []byte {
	start := len(dst)
	// The bit writer relies on zero unary runs even in reused backing arrays.
	dst = append(dst, make([]byte, c.best.size)...)
	writeRicePlan(dst[start:start+riceHeaderSize:len(dst)], samples, c.best)
	return dst
}

func chooseRiceKBinary(values []uint64, maxK uint8) uint8 {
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
