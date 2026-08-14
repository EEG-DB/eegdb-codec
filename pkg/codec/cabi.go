package codec

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// C ABI 状态码，由 EEGDBCodecDecode 返回给 C/Python。
const (
	CABI_OK                = 0 // 成功
	CABIErrInvalidArgument = 1 // 参数非法（负长度、空指针等）
	CABIErrDecode          = 2 // 解压失败
	CABIErrOutputTooSmall  = 3 // 输出缓冲不够（outputLen 仍会写需求长度）
	CABIErrUnsupported     = 4 // 不支持的 dataType+algo 组合
)

// CABIVersion 只读 ABI 版本号，经 EEGDBCodecVersion 导出。
const CABIVersion uint32 = 2

// CABISupported 判断只读解码是否支持该「数据类型 + 算法」组合。
func CABISupported(dataType wire.DataType, algo wire.Algo) bool {
	switch dataType {
	case wire.DataTypeADC_RAW_INT16:
		switch algo {
		case wire.AlgoNone,
			wire.AlgoDeltaBitPack,
			wire.AlgoPredictiveRice,
			wire.AlgoLZ4,
			wire.AlgoZstd,
			wire.AlgoFLAC,
			wire.AlgoWavPack,
			wire.AlgoDWTLossy,
			wire.AlgoDCTLossy,
			wire.AlgoAdaptivePCM:
			return true
		}
	case wire.DataTypeADC_RAW_INT24:
		switch algo {
		case wire.AlgoNone,
			wire.AlgoDeltaBitPack,
			wire.AlgoPredictiveRice,
			wire.AlgoFrameBitPack,
			wire.AlgoLZ4,
			wire.AlgoZstd,
			wire.AlgoFLAC,
			wire.AlgoWavPack,
			wire.AlgoDWTLossy,
			wire.AlgoDCTLossy,
			wire.AlgoAdaptivePCM:
			return true
		}
	case wire.DataTypeFLOAT32, wire.DataTypeFLOAT64:
		switch algo {
		case wire.AlgoNone, wire.AlgoGorillaXOR, wire.AlgoLZ4, wire.AlgoZstd, wire.AlgoUVQuantize:
			return true
		}
	case wire.DataTypeINT64:
		switch algo {
		case wire.AlgoNone, wire.AlgoDeltaOfDeltaS8b, wire.AlgoLZ4, wire.AlgoZstd:
			return true
		}
	}
	return false
}

// DecodeRaw 将 chunk payload 解压为宿主小端原始字节，供 C ABI 拷贝到调用方缓冲。
// 返回值 code 为 CABI_* 状态码；成功时 raw 长度为 numSamples×元素字节数。
func DecodeRaw(dataType wire.DataType, algo wire.Algo, numSamples int, payload []byte) ([]byte, int, error) {
	if numSamples < 0 {
		return nil, CABIErrInvalidArgument, fmt.Errorf("invalid sample count %d", numSamples)
	}
	if !CABISupported(dataType, algo) {
		return nil, CABIErrUnsupported, fmt.Errorf("unsupported data_type=%d algo=%d", dataType, algo)
	}

	var (
		raw []byte
		err error
	)

	switch dataType {
	case wire.DataTypeADC_RAW_INT16:
		var samples []int16
		switch algo {
		case wire.AlgoNone:
			samples, err = decodeRawInt16(payload, numSamples)
		case wire.AlgoDWTLossy, wire.AlgoDCTLossy:
			samples, err = DecodeLossyInt16Range(payload, uint8(algo), numSamples, 0, numSamples)
		default:
			samples, err = DecodeInt16SamplesRange(payload, uint8(algo), numSamples, 0, numSamples)
		}
		if err == nil {
			raw = encodeRawInt16(samples)
		}
	case wire.DataTypeADC_RAW_INT24:
		var samples []int32
		switch algo {
		case wire.AlgoNone:
			samples, err = decodeRawInt24(payload, numSamples)
		case wire.AlgoDWTLossy, wire.AlgoDCTLossy:
			samples, err = DecodeLossyInt32Range(payload, uint8(algo), numSamples, 0, numSamples)
		default:
			samples, err = DecodeInt32SamplesRange(payload, uint8(algo), numSamples, 0, numSamples)
		}
		if err == nil {
			raw = encodeRawInt32(samples)
		}
	case wire.DataTypeFLOAT32:
		var samples []float32
		if algo == wire.AlgoNone {
			samples, err = decodeRawFloat32(payload, numSamples)
		} else if algo == wire.AlgoUVQuantize {
			samples, err = DecodeFloat32Quantized(payload, numSamples)
		} else {
			samples, err = DecodeFloat32Samples(payload, uint8(algo), numSamples)
		}
		if err == nil {
			raw = encodeRawFloat32(samples)
		}
	case wire.DataTypeFLOAT64:
		var samples []float64
		if algo == wire.AlgoNone {
			samples, err = decodeRawFloat64(payload, numSamples)
		} else if algo == wire.AlgoUVQuantize {
			samples, err = DecodeFloat64QuantizedRange(payload, numSamples, 0, numSamples)
		} else {
			samples, err = DecodeFloat64Samples(payload, uint8(algo), numSamples)
		}
		if err == nil {
			raw = encodeRawFloat64(samples)
		}
	case wire.DataTypeINT64:
		var samples []int64
		if algo == wire.AlgoNone {
			samples, err = decodeRawInt64(payload, numSamples)
		} else {
			samples, err = DecodeInt64Samples(payload, uint8(algo), numSamples)
		}
		if err == nil {
			raw = encodeRawInt64(samples)
		}
	default:
		return nil, CABIErrUnsupported, fmt.Errorf("unsupported data type %d", dataType)
	}

	if err != nil {
		return nil, CABIErrDecode, err
	}
	return raw, CABI_OK, nil
}

func decodeRawInt16(data []byte, n int) ([]int16, error) {
	if len(data) != n*2 {
		return nil, errRawSize
	}
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(data[i*2:]))
	}
	return out, nil
}

func decodeRawInt24(data []byte, n int) ([]int32, error) {
	if len(data) != n*3 {
		return nil, errRawSize
	}
	out := make([]int32, n)
	for i := range out {
		v := int32(data[i*3]) | int32(data[i*3+1])<<8 | int32(data[i*3+2])<<16
		if v&0x800000 != 0 {
			v |= ^0xffffff
		}
		out[i] = v
	}
	return out, nil
}

func decodeRawFloat32(data []byte, n int) ([]float32, error) {
	if len(data) != n*4 {
		return nil, errRawSize
	}
	out := make([]float32, n)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return out, nil
}

func decodeRawFloat64(data []byte, n int) ([]float64, error) {
	if len(data) != n*8 {
		return nil, errRawSize
	}
	out := make([]float64, n)
	for i := range out {
		out[i] = math.Float64frombits(binary.LittleEndian.Uint64(data[i*8:]))
	}
	return out, nil
}

func decodeRawInt64(data []byte, n int) ([]int64, error) {
	if len(data) != n*8 {
		return nil, errRawSize
	}
	out := make([]int64, n)
	for i := range out {
		out[i] = int64(binary.LittleEndian.Uint64(data[i*8:]))
	}
	return out, nil
}

type rawSizeError struct{}

func (rawSizeError) Error() string { return "raw payload size mismatch" }

var errRawSize rawSizeError

func encodeRawInt16(samples []int16) []byte {
	out := make([]byte, len(samples)*2)
	for i, v := range samples {
		binary.LittleEndian.PutUint16(out[i*2:], uint16(v))
	}
	return out
}

func encodeRawInt32(samples []int32) []byte {
	out := make([]byte, len(samples)*4)
	for i, v := range samples {
		binary.LittleEndian.PutUint32(out[i*4:], uint32(v))
	}
	return out
}

func encodeRawFloat32(samples []float32) []byte {
	out := make([]byte, len(samples)*4)
	for i, v := range samples {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(v))
	}
	return out
}

func encodeRawFloat64(samples []float64) []byte {
	out := make([]byte, len(samples)*8)
	for i, v := range samples {
		binary.LittleEndian.PutUint64(out[i*8:], math.Float64bits(v))
	}
	return out
}

func encodeRawInt64(samples []int64) []byte {
	out := make([]byte, len(samples)*8)
	for i, v := range samples {
		binary.LittleEndian.PutUint64(out[i*8:], uint64(v))
	}
	return out
}
