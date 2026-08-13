package deltabp

import (
	"encoding/binary"
	"fmt"
)

const (
	residualMagic   = "EDR2"
	residualVersion = 1
	residualHdrSize = 12 // magic + version + width + predictor + reserved + segment count
)

// EncodeResidualSegmentedInt16 stores fixed-width modular prediction residuals.
// The representation is intentionally byte-aligned so Zstd can exploit
// repeated sign/high bytes better than it can after bit packing.
func EncodeResidualSegmentedInt16(samples []int16, segmentSize int, predictor uint8) ([]byte, error) {
	if predictor != predictPrevious && predictor != predictLinear {
		return nil, fmt.Errorf("unsupported residual predictor %d", predictor)
	}
	values := make([]uint32, len(samples))
	for i, v := range samples {
		values[i] = uint32(uint16(v))
	}
	return encodeResidualSegmented(values, 16, segmentSize, predictor)
}

func EncodeResidualSegmentedInt32(samples []int32, segmentSize int, predictor uint8) ([]byte, error) {
	if predictor != predictPrevious && predictor != predictLinear {
		return nil, fmt.Errorf("unsupported residual predictor %d", predictor)
	}
	values := make([]uint32, len(samples))
	for i, v := range samples {
		values[i] = uint32(v)
	}
	return encodeResidualSegmented(values, 32, segmentSize, predictor)
}

func encodeResidualSegmented(samples []uint32, sampleBits uint8, segmentSize int, predictor uint8) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty residual samples")
	}
	if segmentSize <= 1 {
		segmentSize = 250
	}
	segmentCount := (len(samples) + segmentSize - 1) / segmentSize
	bytesPerSample := int(sampleBits / 8)
	out := make([]byte, residualHdrSize, residualHdrSize+len(samples)*bytesPerSample+segmentCount*4)
	copy(out[:4], residualMagic)
	out[4], out[5], out[6] = residualVersion, sampleBits, predictor
	binary.LittleEndian.PutUint32(out[8:12], uint32(segmentCount))
	for start := 0; start < len(samples); start += segmentSize {
		end := start + segmentSize
		if end > len(samples) {
			end = len(samples)
		}
		var count [4]byte
		binary.LittleEndian.PutUint32(count[:], uint32(end-start))
		out = append(out, count[:]...)
		for i := start; i < end; i++ {
			value := samples[i]
			local := i - start
			if local >= predictorSeedCount(predictor, end-start) {
				value -= residualPrediction(samples, i, predictor)
			}
			if sampleBits == 16 {
				out = binary.LittleEndian.AppendUint16(out, uint16(value))
			} else {
				out = binary.LittleEndian.AppendUint32(out, value)
			}
		}
	}
	return out, nil
}

func residualPrediction(values []uint32, i int, predictor uint8) uint32 {
	if predictor == predictLinear {
		return 2*values[i-1] - values[i-2]
	}
	return values[i-1]
}

func isResidualPayload(data []byte) bool {
	return len(data) >= residualHdrSize && string(data[:4]) == residualMagic
}

func decodeResidualInt16Range(data []byte, numSamples, start, end int) ([]int16, error) {
	values, err := decodeResidualRange(data, numSamples, start, end, 16)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(values))
	for i, v := range values {
		out[i] = int16(uint16(v))
	}
	return out, nil
}

func decodeResidualInt32Range(data []byte, numSamples, start, end int) ([]int32, error) {
	values, err := decodeResidualRange(data, numSamples, start, end, 32)
	if err != nil {
		return nil, err
	}
	out := make([]int32, len(values))
	for i, v := range values {
		out[i] = int32(v)
	}
	return out, nil
}

func decodeResidualRange(data []byte, numSamples, start, end int, sampleBits uint8) ([]uint32, error) {
	if len(data) < residualHdrSize || data[4] != residualVersion || data[5] != sampleBits {
		return nil, fmt.Errorf("invalid residual header")
	}
	predictor := data[6]
	if predictor != predictPrevious && predictor != predictLinear {
		return nil, fmt.Errorf("invalid residual predictor %d", predictor)
	}
	segCount := int(binary.LittleEndian.Uint32(data[8:12]))
	if segCount <= 0 || segCount > numSamples {
		return nil, fmt.Errorf("invalid residual segment count %d", segCount)
	}
	bytesPerSample := int(sampleBits / 8)
	off, pos := residualHdrSize, 0
	out := make([]uint32, 0, end-start)
	for segIndex := 0; segIndex < segCount; segIndex++ {
		if off+4 > len(data) {
			return nil, fmt.Errorf("residual segment %d header truncated", segIndex)
		}
		n := int(binary.LittleEndian.Uint32(data[off : off+4]))
		off += 4
		blobLen := n * bytesPerSample
		if n <= 0 || n > numSamples-pos || blobLen > len(data)-off {
			return nil, fmt.Errorf("residual segment %d invalid span", segIndex)
		}
		segStart, segEnd := pos, pos+n
		if segEnd > start && segStart < end {
			values := make([]uint32, n)
			for i := 0; i < n; i++ {
				if sampleBits == 16 {
					values[i] = uint32(binary.LittleEndian.Uint16(data[off+i*2:]))
				} else {
					values[i] = binary.LittleEndian.Uint32(data[off+i*4:])
				}
				if i >= predictorSeedCount(predictor, n) {
					values[i] += residualPrediction(values, i, predictor)
					if sampleBits == 16 {
						values[i] &= 0xffff
					}
				}
			}
			lo, hi := 0, n
			if start > segStart {
				lo = start - segStart
			}
			if end < segEnd {
				hi = end - segStart
			}
			out = append(out, values[lo:hi]...)
		}
		off += blobLen
		pos = segEnd
	}
	if pos != numSamples || off != len(data) || len(out) != end-start {
		return nil, fmt.Errorf("residual payload sample/span mismatch")
	}
	return out, nil
}
