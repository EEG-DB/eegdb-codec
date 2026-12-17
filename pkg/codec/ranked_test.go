package codec

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestRankedPCMSelectionAndRange(t *testing.T) {
	// Irregular quantisation with 63 levels, including one large jump.
	x, y := make([]int16, 4099), make([]int32, 4099)
	state := uint32(94639)
	for i := range x {
		state = state*1664525 + 1013904223
		rank := int((state >> 12) % 63)
		v := rank*707 + rank/3
		if rank == 62 {
			v = 65535
		}
		x[i] = int16(v - 32768)
		y[i] = int32(v + 7700000)
	}
	for _, mode := range []BlockCodec{BlockCodecBalanced, BlockCodecSmallest} {
		a, algo, err := EncodeInt16SamplesWithCodec(x, mode, 256, 1)
		require.NoError(t, err)
		require.Equal(t, wire.AlgoColumnar, algo)
		require.Equal(t, []byte{1, 4}, a[:2])
		b, algo24, err := EncodeInt32SamplesWithCodec(y, mode, 256, 1)
		require.NoError(t, err)
		require.Equal(t, wire.AlgoColumnar, algo24)
		require.Equal(t, []byte{1, 4}, b[:2])
		a2, preferred, err := EncodeInt16SamplesPreferred(x, algo, 256, 1)
		require.NoError(t, err)
		require.Equal(t, algo, preferred)
		require.Equal(t, a, a2)
		b2, preferred, err := EncodeInt32SamplesPreferred(y, algo24, 256, 1)
		require.NoError(t, err)
		require.Equal(t, algo24, preferred)
		require.Equal(t, b, b2)
		for _, r := range [][2]int{{0, len(x)}, {1, 17}, {509, 2051}, {4095, len(x)}} {
			got, err := DecodeInt16SamplesRange(a, algo, len(x), r[0], r[1])
			require.NoError(t, err)
			require.Equal(t, x[r[0]:r[1]], got)
			got24, err := DecodeInt32SamplesRange(b, algo24, len(y), r[0], r[1])
			require.NoError(t, err)
			require.Equal(t, y[r[0]:r[1]], got24)
		}
		_, err = DecodeInt16SamplesRange(b, algo24, len(y), 1, 17)
		require.Error(t, err)
		selector := NewAdaptiveSelector(1, mode)
		for j := 0; j < 3; j++ {
			enc, err := selector.EncodeInt16(10, x, 256)
			require.NoError(t, err)
			require.Equal(t, algo, enc.Algo)
			require.Equal(t, a, enc.Payload)
			enc, err = selector.EncodeInt24(11, y, 256)
			require.NoError(t, err)
			require.Equal(t, algo24, enc.Algo)
			require.Equal(t, b, enc.Payload)
		}
	}
}
