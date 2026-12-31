package codec

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/columnar"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestPCMRangeIndex(t *testing.T) {
	x := make([]int16, 9301)
	y := make([]int32, len(x))
	for i := range x {
		x[i] = int16((i*i%61 - 30) * 101)
		y[i] = int32(x[i]) + 300000
	}
	a, e := rice.EncodePredictiveRiceInt16(x)
	require.NoError(t, e)
	b, e := rice.EncodePredictiveRiceInt32(y)
	require.NoError(t, e)
	for _, method := range []wire.Algo{wire.AlgoPredictiveRice, wire.AlgoColumnar} {
		if method == wire.AlgoColumnar {
			a = columnar.RankedIfSmaller(x, 2*len(x))
			b = columnar.RankedIfSmaller(y, 3*len(y))
		}
		i16, err := NewPCMRangeIndex(a, wire.DataTypeADC_RAW_INT16, method, len(x))
		require.NoError(t, err)
		require.NotNil(t, i16)
		i24, err := NewPCMRangeIndex(b, wire.DataTypeADC_RAW_INT24, method, len(y))
		require.NoError(t, err)
		require.NotNil(t, i24)
		for _, span := range [][2]int{{0, 1}, {0, len(x)}, {2040, 2052}, {8088, 8590}, {9300, 9301}, {5, 5}} {
			lo, hi := span[0], span[1]
			v, e := i16.ReadInt16(lo, hi)
			require.NoError(t, e)
			require.Equal(t, x[lo:hi], v)
			w, e := i24.ReadInt24(lo, hi)
			require.NoError(t, e)
			require.Equal(t, y[lo:hi], w)
			clear(v)
			clear(w)
		}
		_, err = i16.ReadInt24(0, 1)
		require.Error(t, err)
		_, err = i16.ReadInt16(0, len(x)+1)
		require.Error(t, err)
		_, err = NewPCMRangeIndex(a[:len(a)-1], wire.DataTypeADC_RAW_INT16, method, len(x))
		require.Error(t, err)
	}
}

func TestStoredBundleCRCIsReservedForMaintenance(t *testing.T) {
	x := make([]int16, 4096)
	y := make([]int16, len(x))
	for i := range x {
		x[i] = int16(i * 7)
		y[i] = x[i] - 3
	}
	data, err := EncodeMCRiceInt16([][]int16{x, y}, []uint16{0, 1}, 256)
	require.NoError(t, err)
	data[len(data)-1] ^= 1
	_, err = DecodeMCRiceInt16Channels(data, []int{1}, 20, 320)
	require.Error(t, err)
	got, err := ReadStoredRice[int16](data, wire.AlgoMultiChannelRice, []int{1}, 20, 320)
	require.NoError(t, err)
	require.Equal(t, y[20:320], got[0])
	_, err = ReadStoredRice[int16](data[:9], wire.AlgoMultiChannelRice, []int{1}, 20, 320)
	require.Error(t, err)
}
