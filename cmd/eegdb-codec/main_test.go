package main

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

func TestCodecAlgoSupported(t *testing.T) {
	tests := []struct {
		name     string
		dataType uint8
		algo     uint8
		want     bool
	}{
		{"int16 raw", uint8(wire.DataTypeADC_RAW_INT16), uint8(wire.AlgoNone), true},
		{"int16 lz4", uint8(wire.DataTypeADC_RAW_INT16), uint8(wire.AlgoLZ4), true},
		{"int16 lossy dwt", uint8(wire.DataTypeADC_RAW_INT16), uint8(wire.AlgoDWTLossy), true},
		{"int24 frame bitpack", uint8(wire.DataTypeADC_RAW_INT24), uint8(wire.AlgoFrameBitPack), true},
		{"float32 gorilla", uint8(wire.DataTypeFLOAT32), uint8(wire.AlgoGorillaXOR), true},
		{"int64 simple8b", uint8(wire.DataTypeINT64), uint8(wire.AlgoDeltaOfDeltaS8b), true},
		{"float32 rice unsupported", uint8(wire.DataTypeFLOAT32), uint8(wire.AlgoPredictiveRice), false},
		{"events unsupported", uint8(wire.DataTypeEVENT), uint8(wire.AlgoRLE), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := codec.CABISupported(wire.DataType(tt.dataType), wire.Algo(tt.algo))
			if got != tt.want {
				t.Fatalf("CABISupported(%#x, %#x) = %v, want %v", tt.dataType, tt.algo, got, tt.want)
			}
		})
	}
}
