package adaptivepcm

import (
	"encoding/binary"
	"math"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestArchiveFrameRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, n := range []int{1, 2, 3, 4, 5, 17, 255, 256, 1023, 1500, 2047, 2048} {
		x := make([]int16, n)
		for i := range x {
			x[i] = int16(rng.Uint32())
		}
		x[0] = math.MinInt16
		x[n-1] = math.MaxInt16
		for _, kind := range []uint8{frameWavelet, frameAdaptive} {
			u, k := make([]uint64, n), make([]uint8, n)
			plan := planArchive(x, kind, u, k)
			frame := plan.emit(u, k)
			data := appendFrame(newContainer(magic16, n, 1), frame, n)
			got, err := DecodeInt16Range(data, n, 0, n)
			require.NoError(t, err)
			require.Equal(t, x, got)
			_, err = decodeFrame(frame.payload, kind, n, false)
			require.Error(t, err)
			_, err = decodeArchive(frame.payload[:len(frame.payload)-1], kind, n)
			require.Error(t, err)
			_, err = decodeArchive(append(frame.payload, 0), kind, n)
			require.Error(t, err)
			frame.payload[0] = 255
			_, err = decodeArchive(frame.payload, kind, n)
			require.Error(t, err)
		}
	}
}

func TestArchiveStrictBudgetAndRange(t *testing.T) {
	x := make([]int16, 6001)
	for i := range x {
		x[i] = int16(1000 * math.Sin(float64(i)*.06))
	}
	b := ArchiveInt16IfSmaller(x, 2*len(x))
	require.NotEmpty(t, b)
	require.Nil(t, ArchiveInt16IfSmaller(x, len(b)))
	require.Equal(t, b, ArchiveInt16IfSmaller(x, len(b)+1))
	for _, span := range [][2]int{{0, 0}, {1, 6001}, {2000, 2003}, {4001, 4002}, {5999, 6001}} {
		got, err := DecodeInt16Range(b, len(x), span[0], span[1])
		require.NoError(t, err)
		require.Equal(t, x[span[0]:span[1]], got)
	}
	// Reject an oversized frame even when the caller asks for only one point.
	binary.LittleEndian.PutUint32(b[headerSize+4:], maxFrameSamples+1)
	_, err := DecodeInt16Range(b, len(x), 0, 1)
	require.Error(t, err)
}
