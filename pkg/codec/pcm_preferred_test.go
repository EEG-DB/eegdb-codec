package codec

import (
	"bytes"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestPreferredPCMAlgorithmsRoundTrip(t *testing.T) {
	int16Samples := make([]int16, 4096)
	int32Samples := make([]int32, 4096)
	for i := range int16Samples {
		int16Samples[i] = int16(i/7 + (i%13)*3)
		int32Samples[i] = int32(i*19 + (i%17)*101)
	}
	algorithms := []wire.Algo{
		wire.AlgoDeltaBitPack,
		wire.AlgoLZ4,
		wire.AlgoZstd,
		wire.AlgoPredictiveRice,
		wire.AlgoFLAC,
		wire.AlgoWavPack,
		wire.AlgoAdaptivePCM,
		wire.AlgoLPCRice,
		wire.AlgoSharedHuffman,
	}
	for _, algorithm := range algorithms {
		t.Run(algorithm.String(), func(t *testing.T) {
			p16, a16, err := EncodeInt16SamplesPreferred(int16Samples, algorithm, 1000)
			require.NoError(t, err)
			got16, err := DecodeInt16Samples(p16, a16, len(int16Samples))
			require.NoError(t, err)
			require.Equal(t, int16Samples, got16)

			p32, a32, err := EncodeInt32SamplesPreferred(int32Samples, algorithm, 1000)
			require.NoError(t, err)
			got32, err := DecodeInt32Samples(p32, a32, len(int32Samples))
			require.NoError(t, err)
			require.Equal(t, int32Samples, got32)
		})
	}
}

func TestDeltaChoosesSegmentsFromSignal(t *testing.T) {
	const rate = 256
	samples := make([]int16, 60*rate)
	for i := range samples {
		samples[i] = int16(i)
	}
	for _, burst := range []bool{false, true} {
		if burst {
			for i := 30 * rate; i < 30*rate+64; i++ {
				samples[i] = int16(i * 17201)
			}
		}
		payload, algo, err := EncodeInt16SamplesPreferred(samples, wire.AlgoDeltaBitPack, rate)
		require.NoError(t, err)
		require.Equal(t, wire.AlgoDeltaBitPack, algo)
		require.Equal(t, burst, bytes.HasPrefix(payload, []byte("EDBS")))
		decoded, err := DecodeInt16Samples(payload, algo, len(samples))
		require.NoError(t, err)
		require.Equal(t, samples, decoded)
		part, err := DecodeInt16SamplesRange(payload, algo, len(samples), 30*rate-3, 30*rate+70)
		require.NoError(t, err)
		require.Equal(t, samples[30*rate-3:30*rate+70], part)
	}
}
