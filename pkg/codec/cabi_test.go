package codec

import (
	"encoding/binary"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCABISupported(t *testing.T) {
	tests := []struct {
		name     string
		dataType wire.DataType
		algo     wire.Algo
		want     bool
	}{
		{"int16 raw", wire.DataTypeADC_RAW_INT16, wire.AlgoNone, true},
		{"int16 lz4", wire.DataTypeADC_RAW_INT16, wire.AlgoLZ4, true},
		{"int16 lossy dwt", wire.DataTypeADC_RAW_INT16, wire.AlgoDWTLossy, true},
		{"int24 frame bitpack", wire.DataTypeADC_RAW_INT24, wire.AlgoFrameBitPack, true},
		{"int16 adaptive pcm", wire.DataTypeADC_RAW_INT16, wire.AlgoAdaptivePCM, true},
		{"int16 LPC Rice", wire.DataTypeADC_RAW_INT16, wire.AlgoLPCRice, true},
		{"int16 rANS", wire.DataTypeADC_RAW_INT16, wire.AlgoRANS, true},
		{"int24 rANS", wire.DataTypeADC_RAW_INT24, wire.AlgoRANS, true},
		{"int16 columnar", wire.DataTypeADC_RAW_INT16, wire.AlgoColumnar, true},
		{"int24 columnar", wire.DataTypeADC_RAW_INT24, wire.AlgoColumnar, true},
		{"int16 shared Huffman", wire.DataTypeADC_RAW_INT16, wire.AlgoSharedHuffman, true},
		{"int24 shared Huffman", wire.DataTypeADC_RAW_INT24, wire.AlgoSharedHuffman, true},
		{"float32 gorilla", wire.DataTypeFLOAT32, wire.AlgoGorillaXOR, true},
		{"float64 uv", wire.DataTypeFLOAT64, wire.AlgoUVQuantize, true},
		{"int64 simple8b", wire.DataTypeINT64, wire.AlgoDeltaOfDeltaS8b, true},
		{"float32 rice unsupported", wire.DataTypeFLOAT32, wire.AlgoPredictiveRice, false},
		{"events unsupported", wire.DataTypeEVENT, wire.AlgoRLE, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, CABISupported(tt.dataType, tt.algo))
		})
	}
	for _, dataType := range []wire.DataType{wire.DataTypeADC_RAW_INT16, wire.DataTypeADC_RAW_INT24, wire.DataTypeFLOAT32, wire.DataTypeFLOAT64, wire.DataTypeINT64, wire.DataTypeEVENT} {
		for algorithm := wire.AlgoNone; algorithm <= wire.AlgoRANS; algorithm++ {
			assert.Equal(t, Supports(dataType, algorithm), CABISupported(dataType, algorithm), "data type %s algorithm %s", dataType, algorithm)
		}
	}
}

func TestDecodeRawInt16RoundTrip(t *testing.T) {
	samples := []int16{10, 20, -30, 40, 50}
	payload, algo, err := EncodeInt16Samples(samples)
	require.NoError(t, err)

	raw, code, err := DecodeRaw(wire.DataTypeADC_RAW_INT16, wire.Algo(algo), len(samples), payload)
	require.NoError(t, err)
	assert.Equal(t, CABI_OK, code)
	assert.Equal(t, len(samples)*2, len(raw))

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestDecodeRawFloat32RoundTrip(t *testing.T) {
	samples := []float32{1.5, 1.51, 1.505, 2.0}
	payload, algo, err := EncodeFloat32Samples(samples)
	require.NoError(t, err)

	raw, code, err := DecodeRaw(wire.DataTypeFLOAT32, wire.Algo(algo), len(samples), payload)
	require.NoError(t, err)
	assert.Equal(t, CABI_OK, code)
	assert.Equal(t, len(samples)*4, len(raw))
}

func TestColumnarCABIDecodePreservesSignedSamples(t *testing.T) {
	values16 := make([]int16, 257)
	values24 := make([]int32, 257)
	for i := range values16 {
		if i%2 == 0 {
			values16[i] = -32768
			values24[i] = -8388608
		} else {
			values16[i] = 32767
			values24[i] = 8388607
		}
	}
	options := ColumnarOptions{FrameSamples: 128, BitPlanes: true}
	payload16, err := EncodeInt16Columnar(values16, options)
	require.NoError(t, err)
	raw16, code, err := DecodeRaw(wire.DataTypeADC_RAW_INT16, wire.AlgoColumnar, len(values16), payload16)
	require.NoError(t, err)
	require.Equal(t, CABI_OK, code)
	require.Len(t, raw16, len(values16)*2)
	for i, want := range values16 {
		require.Equal(t, want, int16(binary.LittleEndian.Uint16(raw16[i*2:])))
	}
	payload24, err := EncodeInt24Columnar(values24, options)
	require.NoError(t, err)
	raw24, code, err := DecodeRaw(wire.DataTypeADC_RAW_INT24, wire.AlgoColumnar, len(values24), payload24)
	require.NoError(t, err)
	require.Equal(t, CABI_OK, code)
	require.Len(t, raw24, len(values24)*4)
	for i, want := range values24 {
		require.Equal(t, want, int32(binary.LittleEndian.Uint32(raw24[i*4:])))
	}
}

func TestDecodeRawRANS(t *testing.T) {
	a, b := make([]int16, 4103), make([]int32, 4103)
	for i := range a {
		a[i] = int16(i%113 - 56)
		b[i] = -7700000 + int32(101*a[i])
	}
	data16, algo, err := EncodeInt16SamplesPreferred(a, wire.AlgoRANS, 256, 1)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoRANS, algo)
	data24, algo, err := EncodeInt32SamplesPreferred(b, wire.AlgoRANS, 256, 1)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoRANS, algo)
	require.NotEmpty(t, data16)
	require.NotEmpty(t, data24)
	raw16, status, err := DecodeRaw(wire.DataTypeADC_RAW_INT16, wire.AlgoRANS, len(a), data16)
	require.NoError(t, err)
	require.Equal(t, CABI_OK, status)
	require.Len(t, raw16, len(a)*2)
	raw24, status, err := DecodeRaw(wire.DataTypeADC_RAW_INT24, wire.AlgoRANS, len(b), data24)
	require.NoError(t, err)
	require.Equal(t, CABI_OK, status)
	require.Len(t, raw24, len(b)*4)
	for i := range a {
		require.Equal(t, a[i], int16(binary.LittleEndian.Uint16(raw16[2*i:])))
		require.Equal(t, b[i], int32(binary.LittleEndian.Uint32(raw24[4*i:])))
	}
}
