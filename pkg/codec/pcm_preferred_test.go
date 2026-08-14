package codec

import (
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/wire"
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
	}
	for _, algorithm := range algorithms {
		t.Run(algorithm.String(), func(t *testing.T) {
			p16, a16, err := EncodeInt16SamplesPreferred(int16Samples, uint8(algorithm), 1000)
			require.NoError(t, err)
			got16, err := DecodeInt16Samples(p16, a16, len(int16Samples))
			require.NoError(t, err)
			require.Equal(t, int16Samples, got16)

			p32, a32, err := EncodeInt32SamplesPreferred(int32Samples, uint8(algorithm), 1000)
			require.NoError(t, err)
			got32, err := DecodeInt32Samples(p32, a32, len(int32Samples))
			require.NoError(t, err)
			require.Equal(t, int32Samples, got32)
		})
	}
}
