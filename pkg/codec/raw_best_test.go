package codec

import (
	"math"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

func TestBestUsesRawForTinyPCMChunks(t *testing.T) {
	encoded16, algo16, err := EncodeInt16SamplesWithCodec([]int16{123}, BlockCodecSmallest, 256, wire.DefaultSegmentDurationSec)
	if err != nil {
		t.Fatalf("encode int16: %v", err)
	}
	if algo16 != wire.AlgoNone || len(encoded16) != 2 {
		t.Fatalf("int16 best = %s/%d bytes, want raw/2", algo16, len(encoded16))
	}
	decoded16, err := DecodeInt16SamplesRange(encoded16, algo16, 1, 0, 1)
	if err != nil || len(decoded16) != 1 || decoded16[0] != 123 {
		t.Fatalf("decode raw int16 = %v, %v", decoded16, err)
	}

	encoded24, algo24, err := EncodeInt32SamplesWithCodec([]int32{-123456}, BlockCodecSmallest, 256, wire.DefaultSegmentDurationSec)
	if err != nil {
		t.Fatalf("encode int24: %v", err)
	}
	if algo24 != wire.AlgoNone || len(encoded24) != 3 {
		t.Fatalf("int24 best = %s/%d bytes, want raw/3", algo24, len(encoded24))
	}
	decoded24, err := DecodeInt32SamplesRange(encoded24, algo24, 1, 0, 1)
	if err != nil || len(decoded24) != 1 || decoded24[0] != -123456 {
		t.Fatalf("decode raw int24 = %v, %v", decoded24, err)
	}
}

func TestBestNeverExpandsRandomFloatBits(t *testing.T) {
	values32 := make([]float32, 64)
	values64 := make([]float64, 64)
	state := uint64(0x9e3779b97f4a7c15)
	for index := range values32 {
		state = state*6364136223846793005 + 1442695040888963407
		values32[index] = math.Float32frombits(uint32(state))
		state = state*6364136223846793005 + 1442695040888963407
		values64[index] = math.Float64frombits(state)
	}

	payload32, algo32, err := EncodeFloat32SamplesWithCodec(values32, BlockCodecSmallest)
	if err != nil {
		t.Fatalf("encode float32: %v", err)
	}
	if len(payload32) > len(values32)*4 {
		t.Fatalf("float32 Best expanded to %d bytes from %d", len(payload32), len(values32)*4)
	}
	got32, err := DecodeFloat32Samples(payload32, algo32, len(values32))
	if err != nil {
		t.Fatalf("decode float32: %v", err)
	}
	for index := range values32 {
		if math.Float32bits(got32[index]) != math.Float32bits(values32[index]) {
			t.Fatalf("float32 bits differ at %d", index)
		}
	}

	payload64, algo64, err := EncodeFloat64SamplesWithCodec(values64, BlockCodecSmallest)
	if err != nil {
		t.Fatalf("encode float64: %v", err)
	}
	if len(payload64) > len(values64)*8 {
		t.Fatalf("float64 Best expanded to %d bytes from %d", len(payload64), len(values64)*8)
	}
	got64, err := DecodeFloat64Samples(payload64, algo64, len(values64))
	if err != nil {
		t.Fatalf("decode float64: %v", err)
	}
	for index := range values64 {
		if math.Float64bits(got64[index]) != math.Float64bits(values64[index]) {
			t.Fatalf("float64 bits differ at %d", index)
		}
	}
}

func TestBestUsesRawForSingleUniqueEvent(t *testing.T) {
	want := []wire.Event{{Onset: 1, Duration: 2, ChannelID: 3, Code: "X", Description: "Y"}}
	payload, algo, err := EncodeEventsWithCodec(want, BlockCodecSmallest)
	if err != nil {
		t.Fatalf("encode events: %v", err)
	}
	if algo != wire.AlgoNone {
		t.Fatalf("event algorithm = %s, want raw", algo)
	}
	got, err := DecodeEvents(payload, algo, len(want))
	if err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("decoded events = %#v, want %#v", got, want)
	}
}
