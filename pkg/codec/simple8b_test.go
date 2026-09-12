package codec

import (
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/wire"
)

func TestEncodeInt64FallsBackToRawForWideDelta(t *testing.T) {
	want := []int64{0, 1 << 60}
	payload, algo, err := EncodeInt64SamplesWithCodec(want, BlockCodecSmallest)
	if err != nil {
		t.Fatalf("encode int64: %v", err)
	}
	if algo != wire.AlgoNone {
		t.Fatalf("algorithm = %s, want raw", algo)
	}
	got, err := DecodeInt64Samples(payload, algo, len(want))
	if err != nil {
		t.Fatalf("decode int64: %v", err)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("sample %d: got %d, want %d", index, got[index], want[index])
		}
	}
}
