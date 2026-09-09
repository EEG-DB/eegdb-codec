package rice

import (
	"encoding/binary"
	"fmt"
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

func encodePredictiveRice(samples []int32, maxK uint8) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty predictive rice samples")
	}
	partSize := choosePredictiveRicePartitionSize(samples)
	payload := encodeAdaptivePredictiveRice(samples, maxK, partSize)
	if partSize != predictiveRicePartitionStable {
		stableSize := predictiveRicePayloadSize(samples, maxK, predictiveRicePartitionStable)
		if stableSize > 0 && (len(payload) == 0 || stableSize < len(payload)) {
			payload = encodeAdaptivePredictiveRice(samples, maxK, predictiveRicePartitionStable)
		}
	}
	if len(payload) == 0 {
		return nil, fmt.Errorf("predictive rice input exceeds wire limits")
	}
	return payload, nil
}

func predictiveRiceSize(samples []int32, maxK uint8) (int, error) {
	if len(samples) == 0 {
		return 0, fmt.Errorf("empty predictive rice samples")
	}
	partSize := choosePredictiveRicePartitionSize(samples)
	size := predictiveRicePayloadSize(samples, maxK, partSize)
	if partSize != predictiveRicePartitionStable {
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

// chooseRicePredictorSize computes the exact bit cost without materializing a
// residual slice for every predictor. The encoding path still retains the
// winning residuals, but size-only candidate evaluation stays allocation-free.
func chooseRicePredictorSize(samples []int32, maxK uint8) (uint8, uint8, uint64) {
	bestPredictor := ricePredictPrevious
	bestK, bestBits := ricePredictorBitCost(samples, bestPredictor, maxK)
	for _, predictor := range []uint8{ricePredictLinear, ricePredictQuadratic, ricePredictZero} {
		k, cost := ricePredictorBitCost(samples, predictor, maxK)
		if cost < bestBits {
			bestPredictor, bestK, bestBits = predictor, k, cost
		}
	}
	return bestPredictor, bestK, bestBits
}

func ricePredictorBitCost(samples []int32, predictor, maxK uint8) (uint8, uint64) {
	var quotients [32]uint64
	for i := 1; i < len(samples); i++ {
		value := zigZagEncode64(int64(samples[i]) - ricePrediction(samples, i, predictor))
		for k := uint8(0); k <= maxK; k++ {
			quotients[k] += value >> k
		}
	}
	count := uint64(maxInt(0, len(samples)-1))
	bestK := uint8(0)
	bestBits := ^uint64(0)
	for k := uint8(0); k <= maxK; k++ {
		bits := quotients[k] + count*(uint64(k)+1)
		if bits < bestBits {
			bestK, bestBits = k, bits
		}
	}
	return bestK, bestBits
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

// encodeAdaptivePredictiveRice makes partitions independently decodable and chooses
// the cheapest predictor and Rice parameter from the actual residual bit cost.
func encodeAdaptivePredictiveRice(samples []int32, maxK uint8, partSize int) []byte {
	if len(samples) == 0 || partSize <= 0 {
		return nil
	}
	parts := (len(samples) + partSize - 1) / partSize
	if parts > 0xffff || partSize > 0xffff {
		return nil
	}
	out := make([]byte, 16)
	copy(out[:4], predictiveRiceMagic)
	out[4] = predictiveRiceVersion
	binary.LittleEndian.PutUint16(out[12:14], uint16(partSize))
	binary.LittleEndian.PutUint16(out[14:16], uint16(parts))
	for start := 0; start < len(samples); start += partSize {
		end := start + partSize
		if end > len(samples) {
			end = len(samples)
		}
		part := samples[start:end]
		predictor, residuals, k := chooseRicePredictor(part, maxK)
		bw := riceBitWriter{}
		for _, v := range residuals {
			writeRiceCode(&bw, v, k)
		}
		bits := bw.bytes()
		hdr := make([]byte, 12)
		binary.LittleEndian.PutUint16(hdr[0:2], uint16(len(part)))
		hdr[2], hdr[3] = predictor, k
		binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(bits)))
		binary.LittleEndian.PutUint32(hdr[8:12], uint32(part[0]))
		out = append(out, hdr...)
		out = append(out, bits...)
	}
	return out
}

func chooseRicePredictor(samples []int32, maxK uint8) (uint8, []uint64, uint8) {
	bestPredictor := ricePredictPrevious
	bestResiduals := riceResidualsForPredictor(samples, bestPredictor)
	bestK := chooseRiceK(bestResiduals, maxK)
	bestBits := riceEncodedBitCost(bestResiduals, bestK)
	for _, predictor := range []uint8{ricePredictLinear, ricePredictQuadratic, ricePredictZero} {
		residuals := riceResidualsForPredictor(samples, predictor)
		k := chooseRiceK(residuals, maxK)
		cost := riceEncodedBitCost(residuals, k)
		if cost < bestBits {
			bestPredictor, bestResiduals, bestK, bestBits = predictor, residuals, k, cost
		}
	}
	return bestPredictor, bestResiduals, bestK
}

func riceResidualsForPredictor(samples []int32, predictor uint8) []uint64 {
	out := make([]uint64, 0, len(samples)-1)
	for i := 1; i < len(samples); i++ {
		pred := ricePrediction(samples, i, predictor)
		out = append(out, zigZagEncode64(int64(samples[i])-pred))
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

func writeRiceCode(bw *riceBitWriter, v uint64, k uint8) {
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
