package raw

import (
	"encoding/binary"
	"fmt"
	"math"
)

func EncodeInt16(values []int16) []byte {
	payload := make([]byte, len(values)*2)
	for index, value := range values {
		binary.LittleEndian.PutUint16(payload[index*2:], uint16(value))
	}
	return payload
}

func DecodeInt16Range(payload []byte, count, start, end int) ([]int16, error) {
	if len(payload) != count*2 || start < 0 || end < start || end > count {
		return nil, fmt.Errorf("invalid raw int16 payload or range")
	}
	out := make([]int16, end-start)
	for index := range out {
		offset := (start + index) * 2
		out[index] = int16(binary.LittleEndian.Uint16(payload[offset:]))
	}
	return out, nil
}

func EncodeInt24(values []int32) ([]byte, error) {
	payload := make([]byte, len(values)*3)
	for index, value := range values {
		if value < -8388608 || value > 8388607 {
			return nil, fmt.Errorf("raw int24 sample at %d out of range: %d", index, value)
		}
		u := uint32(value)
		offset := index * 3
		payload[offset], payload[offset+1], payload[offset+2] = byte(u), byte(u>>8), byte(u>>16)
	}
	return payload, nil
}

func DecodeInt24Range(payload []byte, count, start, end int) ([]int32, error) {
	if len(payload) != count*3 || start < 0 || end < start || end > count {
		return nil, fmt.Errorf("invalid raw int24 payload or range")
	}
	out := make([]int32, end-start)
	for index := range out {
		offset := (start + index) * 3
		value := uint32(payload[offset]) | uint32(payload[offset+1])<<8 | uint32(payload[offset+2])<<16
		if value&0x800000 != 0 {
			value |= 0xff000000
		}
		out[index] = int32(value)
	}
	return out, nil
}

func EncodeFloat32(values []float32) []byte {
	payload := make([]byte, len(values)*4)
	for index, value := range values {
		binary.LittleEndian.PutUint32(payload[index*4:], math.Float32bits(value))
	}
	return payload
}

func DecodeFloat32(payload []byte, count int) ([]float32, error) {
	return DecodeFloat32Range(payload, count, 0, count)
}

func DecodeFloat32Range(payload []byte, count, start, end int) ([]float32, error) {
	if len(payload) != count*4 || start < 0 || end < start || end > count {
		return nil, fmt.Errorf("raw float32 size mismatch")
	}
	out := make([]float32, end-start)
	for index := range out {
		offset := (start + index) * 4
		out[index] = math.Float32frombits(binary.LittleEndian.Uint32(payload[offset:]))
	}
	return out, nil
}

func EncodeFloat64(values []float64) []byte {
	payload := make([]byte, len(values)*8)
	for index, value := range values {
		binary.LittleEndian.PutUint64(payload[index*8:], math.Float64bits(value))
	}
	return payload
}

func DecodeFloat64(payload []byte, count int) ([]float64, error) {
	return DecodeFloat64Range(payload, count, 0, count)
}

func DecodeFloat64Range(payload []byte, count, start, end int) ([]float64, error) {
	if len(payload) != count*8 || start < 0 || end < start || end > count {
		return nil, fmt.Errorf("raw float64 size mismatch")
	}
	out := make([]float64, end-start)
	for index := range out {
		offset := (start + index) * 8
		out[index] = math.Float64frombits(binary.LittleEndian.Uint64(payload[offset:]))
	}
	return out, nil
}
