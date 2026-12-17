package wire_test

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

func TestDataTypeValues(t *testing.T) {
	if wire.DataTypeADC_RAW_INT16 != 0x01 {
		t.Fatalf("int16: got %#x", wire.DataTypeADC_RAW_INT16)
	}
	if wire.DataTypeEVENT != 0xFF {
		t.Fatalf("event: got %#x", wire.DataTypeEVENT)
	}
}

func TestAlgoValues(t *testing.T) {
	if wire.AlgoUVQuantize != 0x1A {
		t.Fatalf("uv quantize: got %#x", wire.AlgoUVQuantize)
	}
	if wire.AlgoAdaptivePCM != 0x1B {
		t.Fatalf("adaptive pcm: got %#x", wire.AlgoAdaptivePCM)
	}
	if wire.AlgoLPCRice != 0x1C {
		t.Fatalf("LPC Rice: got %#x", wire.AlgoLPCRice)
	}
}
