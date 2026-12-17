package codec

import (
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCachedDiscreteChoiceDoesNotEnableShuffleTrials(t *testing.T) {
	waveform := make([]int16, 1024)
	for i := range waveform {
		waveform[i] = int16(i * 17)
	}
	payload, algo, err := EncodeInt16SamplesPreferred(waveform, wire.AlgoColumnar, 256, 1)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoNone, algo)
	got, err := DecodeInt16Samples(payload, algo, len(waveform))
	require.NoError(t, err)
	require.Equal(t, waveform, got)
	values := make([]int32, len(waveform))
	for i, v := range waveform {
		values[i] = int32(v) * 64
	}
	payload, algo, err = EncodeInt32SamplesPreferred(values, wire.AlgoColumnar, 256, 1)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoNone, algo)
	got24, err := DecodeInt32Samples(payload, algo, len(values))
	require.NoError(t, err)
	require.Equal(t, values, got24)
}
