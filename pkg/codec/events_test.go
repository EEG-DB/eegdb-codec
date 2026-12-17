package codec

import (
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
	"math"
	"testing"
)

func TestDecodeEventsValidatesCountsBeforeAllocating(t *testing.T) {
	for _, tc := range []struct {
		algo  wire.Algo
		data  []byte
		count int
	}{
		{wire.AlgoNone, nil, -1},
		{wire.AlgoNone, nil, math.MaxInt},
		{wire.AlgoNone, make([]byte, 21), 1},
		{wire.AlgoRLE, []byte{255, 255, 255, 127, 0, 0}, math.MaxInt32},
		{wire.AlgoRLE, []byte{0, 0, 0, 0, 255, 255}, 0},
	} {
		got, err := DecodeEvents(tc.data, tc.algo, tc.count)
		require.Error(t, err)
		require.Nil(t, got)
	}
	got, err := DecodeEvents(make([]byte, 22), wire.AlgoNone, 1)
	require.NoError(t, err)
	require.Equal(t, []wire.Event{{}}, got)
}
