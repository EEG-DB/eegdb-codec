package codec

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

var benchmarkBestPayload []byte

func benchmarkEEGInt16() []int16 {
	values := make([]int16, 5120)
	for index := range values {
		values[index] = int16(300 + index/16 + (index%37-18)*3 + (index%11 - 5))
	}
	return values
}

func BenchmarkBestInt16Estimated(b *testing.B) {
	values := benchmarkEEGInt16()
	b.SetBytes(int64(len(values) * 2))
	b.ReportAllocs()
	for iteration := 0; iteration < b.N; iteration++ {
		payload, _, err := EncodeInt16SamplesWithCodec(values, BlockCodecSmallest, 512, wire.DefaultSegmentDurationSec)
		if err != nil {
			b.Fatal(err)
		}
		benchmarkBestPayload = payload
	}
}

func BenchmarkBestInt16AdaptiveStable(b *testing.B) {
	values := benchmarkEEGInt16()
	selector := NewAdaptiveSelector(wire.DefaultSegmentDurationSec, BlockCodecSmallest)
	if _, err := selector.EncodeInt16(1, values, 512); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(values) * 2))
	b.ReportAllocs()
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		result, err := selector.EncodeInt16(1, values, 512)
		if err != nil {
			b.Fatal(err)
		}
		benchmarkBestPayload = result.Payload
	}
}
