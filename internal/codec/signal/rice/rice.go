package rice

import (
	"encoding/binary"
	"fmt"
)

const predictiveRiceMagic = "ERCE"
const predictiveRicePartitionSize = 256
const predictiveRiceVersion = 1

const (
	ricePredictPrevious uint8 = iota
	ricePredictLinear
	ricePredictZero
)

func EncodePredictiveRiceInt16(samples []int16) ([]byte, error) {
	values := make([]int32, len(samples))
	for i, v := range samples {
		values[i] = int32(v)
	}
	return encodePredictiveRice(values, 16)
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

// PredictiveRiceEncodedSizeInt32 returns the exact encoded payload size without
// materializing the Rice bitstream. Multi-channel encoders use it to compare
// parent-channel residuals cheaply before encoding only the winning candidate.
func PredictiveRiceEncodedSizeInt32(samples []int32) (int, error) {
	if len(samples) == 0 {
		return 0, fmt.Errorf("empty predictive rice samples")
	}
	parts := (len(samples) + predictiveRicePartitionSize - 1) / predictiveRicePartitionSize
	if parts > 0xffff {
		return 0, fmt.Errorf("predictive rice input exceeds wire limits")
	}
	size := 16
	residualScratch := make([]uint64, predictiveRicePartitionSize-1)
	for start := 0; start < len(samples); start += predictiveRicePartitionSize {
		end := start + predictiveRicePartitionSize
		if end > len(samples) {
			end = len(samples)
		}
		_, _, bits := chooseRicePredictorParameters(samples[start:end], 31, residualScratch)
		size += 12 + int((bits+7)/8)
	}
	return size, nil
}

func DecodePredictiveRiceInt32Range(payload []byte, numSamples, start, end int) ([]int32, error) {
	return decodePredictiveRice(payload, numSamples, start, end)
}

func encodePredictiveRice(samples []int32, maxK uint8) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty predictive rice samples")
	}
	payload := encodeAdaptivePredictiveRice(samples, maxK, predictiveRicePartitionSize)
	if len(payload) == 0 {
		return nil, fmt.Errorf("predictive rice input exceeds wire limits")
	}
	return payload, nil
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
	residualScratch := make([]uint64, partSize-1)
	for start := 0; start < len(samples); start += partSize {
		end := start + partSize
		if end > len(samples) {
			end = len(samples)
		}
		part := samples[start:end]
		predictor, k, bitCost := chooseRicePredictorParameters(part, maxK, residualScratch)
		residuals := riceResidualsForPredictorInto(part, predictor, residualScratch)
		bw := riceBitWriter{buf: make([]byte, 0, (bitCost+7)/8)}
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

// chooseRicePredictorParameters evaluates predictor and Rice-k combinations
// with one reusable residual buffer. It avoids allocating three residual slices
// merely to discard two of them.
func chooseRicePredictorParameters(samples []int32, maxK uint8, scratch []uint64) (uint8, uint8, uint64) {
	bestPredictor := ricePredictPrevious
	residuals := riceResidualsForPredictorInto(samples, bestPredictor, scratch)
	bestK := chooseRiceK(residuals, maxK)
	bestBits := riceEncodedBitCost(residuals, bestK)
	for _, predictor := range []uint8{ricePredictLinear, ricePredictZero} {
		residuals = riceResidualsForPredictorInto(samples, predictor, scratch)
		k := chooseRiceK(residuals, maxK)
		cost := riceEncodedBitCost(residuals, k)
		if cost < bestBits {
			bestPredictor, bestK, bestBits = predictor, k, cost
		}
	}
	return bestPredictor, bestK, bestBits
}

func riceResidualsForPredictorInto(samples []int32, predictor uint8, scratch []uint64) []uint64 {
	n := len(samples) - 1
	if n < 0 {
		n = 0
	}
	out := scratch[:n]
	for i := 1; i < len(samples); i++ {
		pred := ricePrediction(samples, i, predictor)
		out[i-1] = zigZagEncode64(int64(samples[i]) - pred)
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
		if count <= 0 || count > partSize || predictor > ricePredictZero || k > 31 || off+byteLen > len(payload) {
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
	// C(k)=sum(v>>k)+n*(k+1) is discrete convex. Its forward
	// difference becomes non-negative exactly when
	// sum((v>>k)-(v>>(k+1))) <= n. That predicate is monotonic, so
	// binary search finds the same lowest-cost k as exhaustive search.
	lo, hi := uint8(0), maxK
	for lo < hi {
		mid := lo + (hi-lo)/2
		if riceCostStopsDecreasing(values, mid) {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return lo
}

func riceCostStopsDecreasing(values []uint64, k uint8) bool {
	limit := uint64(len(values))
	var decrease uint64
	for _, v := range values {
		decrease += (v >> k) - (v >> (k + 1))
		if decrease > limit {
			return false
		}
	}
	return true
}

func writeRiceCode(bw *riceBitWriter, v uint64, k uint8) {
	q := v >> k
	bw.writeZeroBits(q)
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

func (w *riceBitWriter) writeZeroBits(count uint64) {
	if count == 0 {
		return
	}
	if w.n != 0 {
		room := uint64(8 - w.n)
		if count < room {
			w.n += uint8(count)
			return
		}
		w.buf = append(w.buf, w.cur)
		w.cur = 0
		w.n = 0
		count -= room
	}
	for count >= 8 {
		w.buf = append(w.buf, 0)
		count -= 8
	}
	w.n = uint8(count)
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
