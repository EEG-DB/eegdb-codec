package rice

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSparseRicePlansAndRanges(t *testing.T) {
	var encoder Encoder
	var c Competition
	for mode := 0; mode < 5; mode++ {
		x := make([]int32, 4400)
		for i := range x {
			switch mode {
			case 0:
				x[i] = -5
			case 1:
				x[i] = int32(2*i - 70)
			case 2:
				x[i] = int32(i * i)
			case 3:
				if i%510 == 0 {
					x[i] = math.MaxInt32
				} else if i%510 == 1 {
					x[i] = math.MinInt32
				}
			case 4:
				if i > 2048 {
					x[i] = int32((i * 9391) % 3713)
				}
			}
		}
		want, err := referenceEncodePredictiveRice(x, 31)
		require.NoError(t, err)
		require.Equal(t, sparseK, want[riceHeaderSize]>>2)
		size, err := PredictiveRiceInt32Size(x)
		require.NoError(t, err)
		require.Equal(t, len(want), size)
		rejected, err := encoder.EncodeIfSmaller(x, size)
		require.NoError(t, err)
		require.Nil(t, rejected)
		encoded, err := encoder.EncodeIfSmaller(x, size+1)
		require.NoError(t, err)
		require.Equal(t, want, encoded)
		c.Reset()
		better, err := c.Consider(x)
		require.NoError(t, err)
		require.True(t, better)
		prefix := make([]byte, 2, len(want)+2)
		require.Equal(t, want, c.AppendTo(prefix, x)[2:])
		for _, r := range [][2]int{{0, len(x)}, {0, 1}, {99, 102}, {556, 2049}, {4095, 4400}} {
			buf := make([]int32, r[1]-r[0])
			got, err := DecodeInt32RangeInto(buf, encoded, len(x), r[0], r[1])
			require.NoError(t, err)
			require.Equal(t, x[r[0]:r[1]], got)
			require.Same(t, &buf[0], &got[0])
		}
	}
}

func TestSparseRiceMalformedRuns(t *testing.T) {
	_, err := DecodePredictiveRiceInt16Range([]byte{'E', 'R', 'C', 'E', predictiveRiceVersion, 1, 0, 1, 0, sparseK << 2, 0, 0}, 1, 0, 1)
	require.Error(t, err)
	for _, bad := range [][]byte{
		{32}, {31}, {1}, {1, 0}, {1, 1}, {30, 2, 1}, {0x80, 0, 1, 30}, {0, 1, 30, 2},
		binary.AppendUvarint([]byte{30}, 1<<35),
		binary.AppendUvarint([]byte{30}, 1<<32),
	} {
		body := append([]byte{'E', 'R', 'C', 'E', predictiveRiceVersion, 32, 0, 1, 0, sparseK << 2, 0, byte(len(bad))}, bad...)
		_, err := DecodePredictiveRiceInt32Range(body, 32, 0, 1)
		require.Error(t, err, "payload=%x", bad)
	}
}

func TestSparseRiceInt16(t *testing.T) {
	x := make([]int16, 1024)
	x[27], x[511], x[1023] = 32767, -32768, 4
	payload, err := EncodePredictiveRiceInt16(x)
	require.NoError(t, err)
	require.Equal(t, sparseK, payload[riceHeaderSize]>>2)
	got, err := DecodePredictiveRiceInt16Range(payload, len(x), 27, len(x))
	require.NoError(t, err)
	require.Equal(t, x[27:], got)
}

func TestRiceRejectsPaddingAndOverflow(t *testing.T) {
	// Two samples, previous predictor, k=0, seed 0, one zero residual.
	base := []byte{'E', 'R', 'C', 'E', predictiveRiceVersion, 2, 0, 1, 0, 0, 0, 1, 1}
	_, err := DecodePredictiveRiceInt16Range(base, 2, 0, 2)
	require.NoError(t, err)
	for _, tail := range [][]byte{{1, 3}, {2, 1, 0}, {9, 1, 0, 0, 0, 0, 0, 0, 0, 0}} {
		data := append(append([]byte{}, base[:11]...), tail...)
		_, err = DecodePredictiveRiceInt16Range(data, 2, 0, 2)
		require.Error(t, err)
	}
	// A +1 residual may not wrap a maximum sample back to its minimum.
	for _, seed := range []int32{math.MaxInt16, math.MaxInt32} {
		data := binary.AppendUvarint(append([]byte{}, base[:10]...), zigZagEncode64(int64(seed)))
		data = append(data, 1, 4)
		if seed == math.MaxInt16 {
			_, err = DecodePredictiveRiceInt16Range(data, 2, 0, 2)
		} else {
			_, err = DecodeInt32RangeInto(nil, data, 2, 0, 2)
		}
		require.Error(t, err)
	}
}
