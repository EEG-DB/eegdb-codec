package codec

import (
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/wire"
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
		for algorithm := wire.AlgoNone; algorithm <= wire.AlgoSharedHuffman; algorithm++ {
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
