package codec

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/columnar"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/lpcrice"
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
	for _, method := range []wire.Algo{wire.AlgoPredictiveRice, wire.AlgoColumnar, wire.AlgoLPCRice, wire.AlgoDeltaBitPack} {
		if method == wire.AlgoLPCRice {
			a, e = lpcrice.EncodeInt16(x)
			require.NoError(t, e)
			b, e = lpcrice.EncodeInt32(y)
			require.NoError(t, e)
		}
		if method == wire.AlgoDeltaBitPack {
			a, e = deltabp.Uniform(x, 256)
			require.NoError(t, e)
			b, e = deltabp.Uniform(y, 256)
			require.NoError(t, e)
		}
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

// Measure steady-state seeks independently of the one-time directory build.
func BenchmarkPCMDirectory(b *testing.B) {
	x := make([]int32, 60000)
	for i := range x {
		x[i] = int32((i*31 + i*i%97) % 32767)
	}
	for _, method := range []wire.Algo{wire.AlgoLPCRice, wire.AlgoDeltaBitPack} {
		var data []byte
		var err error
		if method == wire.AlgoLPCRice {
			data, err = lpcrice.EncodeInt32(x)
		} else {
			data, err = deltabp.Uniform(x, 64)
		}
		require.NoError(b, err)
		idx, err := NewPCMRangeIndex(data, wire.DataTypeADC_RAW_INT24, method, len(x))
		require.NoError(b, err)
		require.NotNil(b, idx)
		for _, indexed := range []bool{false, true} {
			name := "scan"
			if indexed {
				name = "indexed"
			}
			b.Run(method.String()+"/"+name, func(b *testing.B) {
				b.ReportAllocs()
				i := 0
				for b.Loop() {
					i = (i + 997) % (len(x) - 256)
					var got []int32
					var e error
					if indexed {
						got, e = idx.ReadInt24(i, i+256)
					} else {
						got, e = DecodeInt32SamplesRange(data, method, len(x), i, i+256)
					}
					if e != nil || len(got) != 256 || got[255] != x[i+255] {
						b.Fatal("bad range", e)
					}
				}
			})
		}
	}
}
