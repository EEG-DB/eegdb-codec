package gorilla

import (
	"fmt"
	"math"
	"math/bits"
)

// Gorilla wire: [first value LE 4/8 bytes][bit-packed XOR stream]
// Control bit 0 = same as previous; 1 = XOR payload with leading/trailing metadata.

func CompressFloat32(samples []float32) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty float32 samples")
	}
	w := newBitWriter()
	w.writeBits(uint64(math.Float32bits(samples[0])), 32)
	prev := math.Float32bits(samples[0])
	for i := 1; i < len(samples); i++ {
		cur := math.Float32bits(samples[i])
		xor := prev ^ cur
		if xor == 0 {
			w.writeBit(0)
		} else {
			w.writeBit(1)
			leading := uint8(bits.LeadingZeros32(xor))
			trailing := uint8(bits.TrailingZeros32(xor))
			if leading >= 32 {
				leading = 31
			}
			w.writeBits(uint64(leading), 5)
			meaningful := 32 - int(leading) - int(trailing)
			if meaningful < 1 {
				meaningful = 1
			}
			if meaningful > 32 {
				meaningful = 32
			}
			w.writeBits(uint64(meaningful), 6)
			shifted := xor >> trailing
			w.writeBits(uint64(shifted), meaningful)
		}
		prev = cur
	}
	return w.bytes(), nil
}

func DecompressFloat32(data []byte, numSamples int) ([]float32, error) {
	return DecompressFloat32Range(data, numSamples, 0, numSamples)
}

func DecompressFloat32Range(data []byte, numSamples, start, end int) ([]float32, error) {
	if numSamples <= 0 || start < 0 || end < start || end > numSamples {
		return nil, fmt.Errorf("invalid sample count or range")
	}
	if start == end {
		return []float32{}, nil
	}
	r := newBitReader(data)
	first, ok := r.readBits(32)
	if !ok {
		return nil, fmt.Errorf("truncated gorilla float32")
	}
	out := make([]float32, end-start)
	prev := uint32(first)
	if start == 0 {
		out[0] = math.Float32frombits(prev)
	}
	if end == 1 {
		return out, nil
	}
	for i := 1; i < numSamples; i++ {
		bit, ok := r.readBit()
		if !ok {
			return nil, fmt.Errorf("truncated gorilla float32 at %d", i)
		}
		if bit == 0 {
			// The current value is unchanged.
		} else {
			leading, ok := r.readBits(5)
			if !ok {
				return nil, fmt.Errorf("truncated leading at %d", i)
			}
			meaningful, ok := r.readBits(6)
			if !ok {
				return nil, fmt.Errorf("truncated meaningful at %d", i)
			}
			m := int(meaningful)
			if m < 1 {
				m = 1
			}
			payload, ok := r.readBits(m)
			if !ok {
				return nil, fmt.Errorf("truncated payload at %d", i)
			}
			trailing := 32 - int(leading) - m
			if trailing < 0 {
				trailing = 0
			}
			prev ^= uint32(payload) << trailing
		}
		if i >= start && i < end {
			out[i-start] = math.Float32frombits(prev)
		}
		if i+1 == end {
			break
		}
	}
	return out, nil
}

func CompressFloat64(samples []float64) ([]byte, error) {
	if len(samples) == 0 {
		return nil, fmt.Errorf("empty float64 samples")
	}
	w := newBitWriter()
	w.writeBits(math.Float64bits(samples[0]), 64)
	prev := math.Float64bits(samples[0])
	for i := 1; i < len(samples); i++ {
		cur := math.Float64bits(samples[i])
		xor := prev ^ cur
		if xor == 0 {
			w.writeBit(0)
		} else {
			w.writeBit(1)
			leading := uint8(bits.LeadingZeros64(xor))
			trailing := uint8(bits.TrailingZeros64(xor))
			if leading >= 64 {
				leading = 63
			}
			w.writeBits(uint64(leading), 6)
			meaningful := 64 - int(leading) - int(trailing)
			if meaningful < 1 {
				meaningful = 1
			}
			if meaningful > 64 {
				meaningful = 64
			}
			w.writeBits(uint64(meaningful), 7)
			shifted := xor >> trailing
			w.writeBits(shifted, meaningful)
		}
		prev = cur
	}
	return w.bytes(), nil
}

func DecompressFloat64(data []byte, numSamples int) ([]float64, error) {
	return DecompressFloat64Range(data, numSamples, 0, numSamples)
}

func DecompressFloat64Range(data []byte, numSamples, start, end int) ([]float64, error) {
	if numSamples <= 0 || start < 0 || end < start || end > numSamples {
		return nil, fmt.Errorf("invalid sample count or range")
	}
	if start == end {
		return []float64{}, nil
	}
	r := newBitReader(data)
	first, ok := r.readBits(64)
	if !ok {
		return nil, fmt.Errorf("truncated gorilla float64")
	}
	out := make([]float64, end-start)
	prev := first
	if start == 0 {
		out[0] = math.Float64frombits(prev)
	}
	if end == 1 {
		return out, nil
	}
	for i := 1; i < numSamples; i++ {
		bit, ok := r.readBit()
		if !ok {
			return nil, fmt.Errorf("truncated gorilla float64 at %d", i)
		}
		if bit == 0 {
			// The current value is unchanged.
		} else {
			leading, ok := r.readBits(6)
			if !ok {
				return nil, fmt.Errorf("truncated leading at %d", i)
			}
			meaningful, ok := r.readBits(7)
			if !ok {
				return nil, fmt.Errorf("truncated meaningful at %d", i)
			}
			m := int(meaningful)
			if m < 1 {
				m = 1
			}
			payload, ok := r.readBits(m)
			if !ok {
				return nil, fmt.Errorf("truncated payload at %d", i)
			}
			trailing := 64 - int(leading) - m
			if trailing < 0 {
				trailing = 0
			}
			prev ^= payload << trailing
		}
		if i >= start && i < end {
			out[i-start] = math.Float64frombits(prev)
		}
		if i+1 == end {
			break
		}
	}
	return out, nil
}

type bitWriter struct {
	buf    []byte
	bitPos uint
}

func newBitWriter() *bitWriter { return &bitWriter{} }

func (w *bitWriter) writeBit(v uint8) {
	w.writeBits(uint64(v&1), 1)
}

func (w *bitWriter) writeBits(v uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		if w.bitPos%8 == 0 {
			w.buf = append(w.buf, 0)
		}
		byteIdx := w.bitPos / 8
		bit := (v >> uint(i)) & 1
		w.buf[byteIdx] |= byte(bit) << (7 - (w.bitPos % 8))
		w.bitPos++
	}
}

func (w *bitWriter) bytes() []byte {
	if len(w.buf) == 0 {
		return []byte{}
	}
	out := make([]byte, len(w.buf))
	copy(out, w.buf)
	return out
}

type bitReader struct {
	data   []byte
	bitPos uint
}

func newBitReader(data []byte) *bitReader { return &bitReader{data: data} }

func (r *bitReader) readBit() (uint8, bool) {
	v, ok := r.readBits(1)
	return uint8(v), ok
}

func (r *bitReader) readBits(n int) (uint64, bool) {
	var v uint64
	for i := 0; i < n; i++ {
		byteIdx := int(r.bitPos / 8)
		if byteIdx >= len(r.data) {
			return 0, false
		}
		bit := (r.data[byteIdx] >> (7 - (r.bitPos % 8))) & 1
		v = (v << 1) | uint64(bit)
		r.bitPos++
	}
	return v, true
}
