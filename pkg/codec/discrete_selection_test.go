package codec

import (
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestTriggerChannelColdSelection(t *testing.T) {
	v := make([]int16, 4096)
	v[123], v[3040] = 30000, -30000
	for _, mode := range []BlockCodec{BlockCodecBalanced, BlockCodecSmallest} {
		data, algo, err := EncodeInt16SamplesWithCodec(v, mode, 256, 1)
		require.NoError(t, err)
		require.Equal(t, wire.AlgoColumnar, algo)
		got, err := DecodeInt16SamplesRange(data, algo, len(v), 120, 130)
		require.NoError(t, err)
		require.Equal(t, v[120:130], got)
		w := make([]int32, len(v))
		w[123], w[3040] = 8000000, -8000000
		data, algo, err = EncodeInt32SamplesWithCodec(w, mode, 256, 1)
		require.NoError(t, err)
		require.Equal(t, wire.AlgoColumnar, algo)
		values, err := DecodeInt32SamplesRange(data, algo, len(w), 120, 130)
		require.NoError(t, err)
		require.Equal(t, w[120:130], values)
	}
}
