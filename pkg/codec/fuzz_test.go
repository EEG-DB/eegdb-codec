package codec

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

const maxFuzzSamples = 2048

func FuzzDecodeInt16SamplesRange(f *testing.F) {
	samples := make([]int16, 600)
	for i := range samples {
		samples[i] = int16((i%97)*31 - (i%23)*17)
	}
	for _, algo := range []wire.Algo{
		wire.AlgoNone,
		wire.AlgoDeltaBitPack,
		wire.AlgoLZ4,
		wire.AlgoZstd,
		wire.AlgoPredictiveRice,
		wire.AlgoLPCRice,
		wire.AlgoFLAC,
		wire.AlgoWavPack,
		wire.AlgoAdaptivePCM,
	} {
		payload, encodedAlgo, err := EncodeInt16SamplesPreferred(samples, algo, 256, wire.DefaultSegmentDurationSec)
		if err != nil {
			f.Fatalf("seed %s: %v", algo, err)
		}
		f.Add(payload, uint8(encodedAlgo), uint16(len(samples)), uint16(123), uint16(477))
	}

	f.Fuzz(func(t *testing.T, payload []byte, encodedAlgo uint8, countRaw, startRaw, endRaw uint16) {
		if len(payload) > 1<<20 {
			t.Skip()
		}
		count, start, end := fuzzRange(countRaw, startRaw, endRaw)
		decoded, err := DecodeInt16SamplesRange(payload, wire.Algo(encodedAlgo), count, start, end)
		if err == nil && len(decoded) != end-start {
			t.Fatalf("decoded %d samples, want %d", len(decoded), end-start)
		}
	})
}

func FuzzDecodeInt24SamplesRange(f *testing.F) {
	samples := make([]int32, 600)
	for i := range samples {
		samples[i] = int32((i%113)*1703 - (i%29)*911)
	}
	for _, algo := range []wire.Algo{
		wire.AlgoNone,
		wire.AlgoDeltaBitPack,
		wire.AlgoLZ4,
		wire.AlgoZstd,
		wire.AlgoPredictiveRice,
		wire.AlgoLPCRice,
		wire.AlgoFrameBitPack,
		wire.AlgoFLAC,
		wire.AlgoWavPack,
		wire.AlgoAdaptivePCM,
	} {
		payload, encodedAlgo, err := EncodeInt32SamplesPreferred(samples, algo, 256, wire.DefaultSegmentDurationSec)
		if err != nil {
			f.Fatalf("seed %s: %v", algo, err)
		}
		f.Add(payload, uint8(encodedAlgo), uint16(len(samples)), uint16(123), uint16(477))
	}

	f.Fuzz(func(t *testing.T, payload []byte, encodedAlgo uint8, countRaw, startRaw, endRaw uint16) {
		if len(payload) > 1<<20 {
			t.Skip()
		}
		count, start, end := fuzzRange(countRaw, startRaw, endRaw)
		decoded, err := DecodeInt32SamplesRange(payload, wire.Algo(encodedAlgo), count, start, end)
		if err == nil && len(decoded) != end-start {
			t.Fatalf("decoded %d samples, want %d", len(decoded), end-start)
		}
	})
}

func fuzzRange(countRaw, startRaw, endRaw uint16) (count, start, end int) {
	count = int(countRaw) % (maxFuzzSamples + 1)
	start = int(startRaw) % (count + 1)
	end = int(endRaw) % (count + 1)
	if start > end {
		start, end = end, start
	}
	return count, start, end
}
