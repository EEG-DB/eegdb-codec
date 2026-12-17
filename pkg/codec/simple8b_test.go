package codec

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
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

func BenchmarkEncodeInt64Balanced(b *testing.B) {
	samples := make([]int64, 1<<18)
	for i := range samples {
		samples[i] = int64(i)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(samples)) * 8)
	for b.Loop() {
		_, _, err := EncodeInt64SamplesWithCodec(samples, BlockCodecBalanced)
		if err != nil {
			b.Fatal(err)
		}
	}
}
