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
			p16, a16, err := EncodeInt16SamplesPreferred(int16Samples, algorithm, 1000, wire.DefaultSegmentDurationSec)
			require.NoError(t, err)
			got16, err := DecodeInt16Samples(p16, a16, len(int16Samples))
			require.NoError(t, err)
			require.Equal(t, int16Samples, got16)

			p32, a32, err := EncodeInt32SamplesPreferred(int32Samples, algorithm, 1000, wire.DefaultSegmentDurationSec)
			require.NoError(t, err)
			got32, err := DecodeInt32Samples(p32, a32, len(int32Samples))
			require.NoError(t, err)
			require.Equal(t, int32Samples, got32)
		})
	}
}

func TestSegmentDurationIsExplicitPerEncoding(t *testing.T) {
	samples := make([]int16, 1500)
	for i := range samples {
		samples[i] = int16(i/5 + i%11)
	}
	short, shortAlgo, err := EncodeInt16SamplesPreferred(samples, wire.AlgoDeltaBitPack, 1000, 0.5)
	require.NoError(t, err)
	long, longAlgo, err := EncodeInt16SamplesPreferred(samples, wire.AlgoDeltaBitPack, 1000, 2)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoDeltaBitPack, shortAlgo)
	require.Equal(t, wire.AlgoDeltaBitPack, longAlgo)
	require.True(t, bytes.HasPrefix(short, []byte("EDBS")))
	require.False(t, bytes.HasPrefix(long, []byte("EDBS")))

	decodedShort, err := DecodeInt16Samples(short, shortAlgo, len(samples))
	require.NoError(t, err)
	decodedLong, err := DecodeInt16Samples(long, longAlgo, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, decodedShort)
	require.Equal(t, samples, decodedLong)
}
