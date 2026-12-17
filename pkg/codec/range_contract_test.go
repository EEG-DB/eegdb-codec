package codec

import (
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestHalfOpenPCMRange(t *testing.T) {
	src := synthInt16(256)
	for _, alg := range []wire.Algo{wire.AlgoFLAC, wire.AlgoWavPack, wire.AlgoDeltaBitPack, wire.AlgoPredictiveRice} {
		t.Run(alg.String(), func(t *testing.T) {
			payload, algo, err := EncodeInt16SamplesPreferred(src, alg, 256, 1)
			require.NoError(t, err)
			require.Equal(t, alg, algo)
			checkPCMRange(t, src, func(start, end int) ([]int16, error) {
				return DecodeInt16SamplesRange(payload, algo, len(src), start, end)
			})
		})
	}
	for _, tc := range []struct {
		name   string
		encode func([][]int16, []uint16, float64) ([]byte, error)
		decode func([]byte, int, int, int) ([]int16, error)
	}{
		{"GraphRice", EncodeGraphRiceInt16, DecodeGraphRiceInt16Channel},
		{"MCRice", EncodeMCRiceInt16, DecodeMCRiceInt16Channel},
		{"MCFB", EncodeMCFBInt16, DecodeMCFBInt16Channel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle, err := tc.encode([][]int16{src, src}, []uint16{0, 1}, 256)
			require.NoError(t, err)
			checkPCMRange(t, src, func(start, end int) ([]int16, error) { return tc.decode(bundle, 1, start, end) })
		})
	}
}

func checkPCMRange(t *testing.T, src []int16, decode func(int, int) ([]int16, error)) {
	t.Helper()
	for _, pos := range []int{0, 1, len(src)} {
		got, err := decode(pos, pos)
		require.NoError(t, err)
		require.Empty(t, got)
	}
	for _, bounds := range [][2]int{{-1, 0}, {1, 0}, {0, len(src) + 1}} {
		_, err := decode(bounds[0], bounds[1])
		require.Error(t, err)
	}
	got, err := decode(0, len(src))
	require.NoError(t, err)
	require.Equal(t, src, got)
}
