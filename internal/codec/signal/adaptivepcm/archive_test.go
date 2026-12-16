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
			data := plan.appendTo(newContainer(magic16, n, 1), u, k)
			frame := frameCandidate{kind: kind, payload: data[headerSize+frameHeaderSize:]}
			got, err := DecodeInt16Range(data, n, 0, n)
			require.NoError(t, err)
			require.Equal(t, x, got)
			err = decodeFrameInto(make([]int32, n), frame.payload, kind, n, 0)
			require.Error(t, err)
			err = decodeArchiveInto(got, frame.payload[:len(frame.payload)-1], kind, n, 0)
			require.Error(t, err)
			err = decodeArchiveInto(got, append(frame.payload, 0), kind, n, 0)
			require.Error(t, err)
			frame.payload[0] = 255
			err = decodeArchiveInto(got, frame.payload, kind, n, 0)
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

func TestArchiveMixesFlatAndChangingFrames(t *testing.T) {
	x := make([]int16, 2*maxFrameSamples)
	rng := rand.New(rand.NewSource(4))
	var previous int16
	for i := 0; i < maxFrameSamples; i++ {
		x[i] = -100
		// Repeated changes in noise amplitude suit a moving
		// Rice parameter. The preceding plateau needs just a Delta seed.
		previous += int16(rng.Intn(32)-16) << (i % 256 / 32)
		x[maxFrameSamples+i] = previous
	}
	encoded := ArchiveInt16IfSmaller(x, 2*len(x))
	require.NotEmpty(t, encoded)
	require.Equal(t, frameDelta, encoded[headerSize])
	second := headerSize + frameHeaderSize + 3
	require.Contains(t, []byte{frameWavelet, frameAdaptive}, encoded[second])
	require.Nil(t, ArchiveInt16IfSmaller(x, len(encoded)))
	require.Equal(t, encoded, ArchiveInt16IfSmaller(x, len(encoded)+1))
	// A subsequent pooled encode must not overwrite the old winner.
	require.NotEmpty(t, ArchiveInt16IfSmaller(make([]int16, len(x)), 2*len(x)))
	got, err := DecodeInt16Range(encoded, len(x), 2046, 4094)
	require.NoError(t, err)
	require.Equal(t, x[2046:4094], got)
}

func TestArchivePrunesBelowMinimum(t *testing.T) {
	x := make([]int16, maxFrameSamples*3)
	minimum := headerSize + (frameHeaderSize+3)*3
	require.Nil(t, ArchiveInt16IfSmaller(x, minimum))
	require.Len(t, ArchiveInt16IfSmaller(x, minimum+1), minimum)
}
