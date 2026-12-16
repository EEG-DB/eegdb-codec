package columnar

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLongRunsSurviveDictionaryOverflow(t *testing.T) {
	x := make([]int16, 4096)
	for i := range x {
		x[i] = int16(i / 64)
	}
	data, ok := Discrete(x)
	require.True(t, ok)
	require.Equal(t, byte(0), data[1])
	require.Len(t, data, 2+64*2)
	got, err := Decode16(data, len(x), 61, 2070)
	require.NoError(t, err)
	require.Equal(t, x[61:2070], got)
	_, ok = DiscreteIfSmaller(x, len(data))
	require.False(t, ok)
	same, ok := DiscreteIfSmaller(x, len(data)+1)
	require.True(t, ok)
	require.Equal(t, data, same)
}

func TestDictionaryBitWidths(t *testing.T) {
	for n := 1; n <= 16; n++ {
		x := make([]int32, 331)
		for i := range x {
			x[i] = int32(i%n-8) << 17
		}
		data, ok := Discrete(x)
		require.True(t, ok)
		require.Equal(t, byte(1), data[1])
		got, err := Decode24(data, len(x), 1, len(x))
		require.NoError(t, err)
		require.Equal(t, x[1:], got)
		_, ok = DiscreteIfSmaller(x, len(data))
		require.False(t, ok)
	}
}
