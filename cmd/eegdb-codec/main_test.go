package main

import (
	"testing"

	"github.com/tomuGo/eegdb-codec/pkg/common"
)

func TestCodecAlgoSupported(t *testing.T) {
	tests := []struct {
		name     string
		dataType uint8
		algo     uint8
		want     bool
	}{
		{"int16 raw", common.DataTypeADC_RAW_INT16, common.CompressNone, true},
		{"int16 lz4", common.DataTypeADC_RAW_INT16, common.CompressLZ4, true},
		{"int16 lossy dwt", common.DataTypeADC_RAW_INT16, common.CompressDWTLossy, true},
		{"int24 frame bitpack", common.DataTypeADC_RAW_INT24, common.CompressFrameBitPack, true},
		{"float32 gorilla", common.DataTypeFLOAT32, common.CompressGorillaXOR, true},
		{"int64 simple8b", common.DataTypeINT64, common.CompressDeltaOfDeltaS8b, true},
		{"float32 rice unsupported", common.DataTypeFLOAT32, common.CompressPredictiveRice, false},
		{"events unsupported", common.DataTypeEVENT, common.CompressRLE, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := codecAlgoSupported(tt.dataType, tt.algo); got != tt.want {
				t.Fatalf("codecAlgoSupported(%#x, %#x) = %v, want %v", tt.dataType, tt.algo, got, tt.want)
			}
		})
	}
}
