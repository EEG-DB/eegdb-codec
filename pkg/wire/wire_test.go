package wire_test

import (
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/wire"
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

func TestManifestMatchesLegacyPythonNames(t *testing.T) {
	want := map[string]uint8{
		"DT_INT16":             0x01,
		"ALGO_NONE":            0x00,
		"ALGO_PREDICTIVE_RICE": 0x17,
	}
	for _, c := range wire.DataTypeConstants() {
		if v, ok := want[c.Name]; ok && c.Value != v {
			t.Fatalf("%s: got %#x want %#x", c.Name, c.Value, v)
		}
	}
	for _, c := range wire.AlgoConstants() {
		if v, ok := want[c.Name]; ok && c.Value != v {
			t.Fatalf("%s: got %#x want %#x", c.Name, c.Value, v)
		}
	}
}
