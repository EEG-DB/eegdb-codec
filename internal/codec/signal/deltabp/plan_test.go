package deltabp

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSegmentShiftAndRanges(t *testing.T) {
	x := make([]int16, 517)
	y := make([]int32, 517)
	for i := range x {
		x[i] = int16(16*(i%37-18) - 3)
		y[i] = int32(256*(i%41-20) + 37)
	}
	data, err := EncodeSegmentedInt16(x, 256)
	require.NoError(t, err)
	require.NotZero(t, data[14]&shiftedDelta)
	require.Equal(t, byte(4), data[15])
	require.Equal(t, len(data), SegmentedSize(x, 256))
	got, err := DecodeSegmentedInt16Range(data, len(x), 155, 511)
	require.NoError(t, err)
	require.Equal(t, x[155:511], got)
	rejected, err := EncodeSegmentedInt16IfSmaller(x, 256, len(data))
	require.NoError(t, err)
	require.Nil(t, rejected)
	for _, bad := range []byte{0, 16, 255} {
		data[15] = bad
		_, err = DecodeSegmentedInt16(data, len(x))
		require.Error(t, err)
	}
	var plan Plan[int32]
	size := Analyze(y, 1024, &plan)
	data, err = plan.Encode()
	require.NoError(t, err)
	require.Len(t, data, size)
	require.Equal(t, byte(8), data[5])
	out, err := DecodeSegmentedInt32Range(data, len(y), 3, 502)
	require.NoError(t, err)
	require.Equal(t, y[3:502], out)
	_, err = DecodeSegmentedInt32(data[:5], len(y))
	require.Error(t, err)
	require.Zero(t, segmentLayout([]int16{1, 3}).shift)
}

func TestMinimumSignedWidth(t *testing.T) {
	for _, c := range []struct {
		x    []int16
		want uint8
	}{
		{[]int16{0, 0, 0}, 0},
		{[]int16{0, -1, -1, -2}, 1},
		{[]int16{0, -8, -1}, 4},
		{[]int16{0, -8, 0}, 5},
		{[]int16{0, math.MinInt16}, 16},
		{[]int16{math.MinInt16, math.MaxInt16}, 17},
	} {
		require.Equal(t, c.want, BestBitWidth(c.x))
		data, err := DeltaBitPackCompress(c.x)
		require.NoError(t, err)
		require.Equal(t, c.want, data[2])
		got, err := DeltaBitPackDecompress(data, len(c.x))
		require.NoError(t, err)
		require.Equal(t, c.x, got)
	}
	require.Equal(t, uint8(24), BestBitWidthInt32([]int32{0, -1 << 23, -1}))
	require.Equal(t, uint8(33), BestBitWidthInt32([]int32{math.MinInt32, math.MaxInt32}))
}

func TestPlanMatchesSegmentedEncoding(t *testing.T) {
	x, y := make([]int16, 513), make([]int32, 513)
	for i := range x {
		x[i] = int16(-i / 2)
		y[i] = int32(x[i]) << 12
	}
	for _, n := range []int{0, 8, 256, 513, 1000} {
		var a Plan[int16]
		var b Plan[int32]
		expected, err := EncodeSegmentedInt16(x, n)
		require.NoError(t, err)
		require.Equal(t, len(expected), Analyze(x, n, &a))
		require.Equal(t, a.Size(), SegmentedSize(x, n))
		actual, err := a.Encode()
		require.NoError(t, err)
		require.Equal(t, expected, actual)
		got16, err := DecodeSegmentedInt16Range(actual, len(x), 7, 511)
		require.NoError(t, err)
		require.Equal(t, x[7:511], got16)

		expected, err = EncodeSegmentedInt32(y, n)
		require.NoError(t, err)
		require.Equal(t, len(expected), Analyze(y, n, &b))
		require.Equal(t, b.Size(), SegmentedSize(y, n))
		actual, err = b.Encode()
		require.NoError(t, err)
		require.Equal(t, expected, actual)
		got24, err := DecodeSegmentedInt32Range(actual, len(y), 7, 511)
		require.NoError(t, err)
		require.Equal(t, y[7:511], got24)
	}
}

func TestUnpackWindowAllWidthsAndTails(t *testing.T) {
	for width := uint(1); width <= 33; width++ {
		for n := 2; n < 75; n++ {
			x := make([]int32, n)
			for i := range x {
				if width == 33 {
					x[i] = math.MaxInt32
					if i%2 == 1 {
						x[i] = math.MinInt32
					}
				} else if width == 1 {
					x[i] = -int32(i)
				} else if i%2 == 1 {
					x[i] = -(1 << (width - 2))
				}
			}
			frame := appendDelta(nil, x, 5, width)
			for _, start := range []int{0, n / 2, n - 1} {
				got := make([]int32, n-start)
				require.NoError(t, DecodeFrameInto(got, frame, n, start))
				require.Equal(t, x[start:], got)
			}
			_, err := DeltaBitPackDecompressInt32(frame[:len(frame)-1], n)
			require.Error(t, err)
		}
	}
}
