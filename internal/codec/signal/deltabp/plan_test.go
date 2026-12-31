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
	data, err := Uniform(x, 256)
	require.NoError(t, err)
	require.NotZero(t, data[14]&shiftedDelta)
	require.Equal(t, byte(4), data[15])
	require.Equal(t, len(data), analyze(x, 256, 1, nil))
	got, err := DecodeSegmentedInt16Range(data, len(x), 155, 511)
	require.NoError(t, err)
	require.Equal(t, x[155:511], got)
	rejected, err := EncodeIfSmaller(x, Analyze(x, nil))
	require.NoError(t, err)
	require.Nil(t, rejected)
	for _, bad := range []byte{0, 16, 255} {
		data[15] = bad
		_, err = DecodeSegmentedInt16(data, len(x))
		require.Error(t, err)
	}
	var plan Plan[int32]
	size := Analyze(y, &plan)
	data, err = plan.Encode()
	require.NoError(t, err)
	require.Len(t, data, size)
	// An adaptive plan can put the first seed after the EDBS header.
	offset := 0
	if plan.Segmented() {
		offset = 12
	}
	require.Equal(t, byte(8), data[offset+5])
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
	for _, n := range []int{1, 8, 255, 256, 511, 512, 513} {
		var a Plan[int16]
		var b Plan[int32]
		expected, err := Encode(x[:n])
		require.NoError(t, err)
		require.Equal(t, len(expected), Analyze(x[:n], &a))
		require.Equal(t, a.Size(), Analyze(x[:n], nil))
		actual, err := a.Encode()
		require.NoError(t, err)
		require.Equal(t, expected, actual)
		got16, err := DecodeSegmentedInt16(actual, n)
		require.NoError(t, err)
		require.Equal(t, x[:n], got16)
		expected, err = Encode(y[:n])
		require.NoError(t, err)
		require.Equal(t, len(expected), Analyze(y[:n], &b))
		require.Equal(t, b.Size(), Analyze(y[:n], nil))
		actual, err = b.Encode()
		require.NoError(t, err)
		require.Equal(t, expected, actual)
		got24, err := DecodeSegmentedInt32(actual, n)
		require.NoError(t, err)
		require.Equal(t, y[:n], got24)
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

func TestVariableSegmentsIsolateBurst(t *testing.T) {
	x := make([]int16, 1024)
	for i := range x {
		x[i] = int16(i)
	}
	for i := 448; i < 512; i++ {
		x[i] = int16(i * 17201)
	}
	for _, depth := range []int{8, 32} {
		var p Plan[int16]
		analyze(x, 512/depth, depth, &p)
		require.True(t, p.Segmented())
		data, err := p.Encode()
		require.NoError(t, err)
		require.Len(t, data, p.Size())
		uniform, err := Uniform(x, 512)
		require.NoError(t, err)
		require.Less(t, len(data), len(uniform))
		got, err := DecodeSegmentedInt16Range(data, len(x), 421, 558)
		require.NoError(t, err)
		require.Equal(t, x[421:558], got)
	}
}

func TestAdaptivePlanCost(t *testing.T) {
	// On short inputs every edge is eligible. Rescan independently to
	// check header costs, seed resets, shifts and byte rounding.
	for _, n := range []int{1, 2, 17, 32, 63, 125, 251, 511, 512} {
		x := make([]int32, n)
		for i := range x {
			x[i] = int32((i*i%911)-455) << 8
		}
		var p Plan[int32]
		Analyze(x, &p)
		costs := make([]int, len(p.path))
		costs[0] = 8
		for i := 1; i < len(p.path); i++ {
			end := p.boundary(i)
			costs[i] = math.MaxInt
			for j := i - 1; j >= 0; j-- {
				values := x[p.boundary(j):end]
				size := segmentLayout(values).size(len(values), 5)
				if j != 0 || end != len(x) {
					size += 4 + costs[j]
				}
				costs[i] = min(costs[i], size)
			}
		}
		require.Equal(t, costs[len(costs)-1], p.Size())
	}
}

func TestExtendLongRunsAroundBurst(t *testing.T) {
	// Both plateaus exceed the search history and the former 4s cap at 256 Hz.
	x := make([]int32, 16387)
	for i := 8192; i < 8256; i++ {
		x[i] = int32(i*17201) << 8
	}
	for _, budget := range []struct{ stride, depth int }{{64, 8}, {16, maxLookback}} {
		var p Plan[int32]
		analyze(x, budget.stride, budget.depth, &p)
		last := len(p.path) - 1
		require.True(t, p.Segmented())
		require.Greater(t, p.boundary(last)-p.boundary(last-int(p.path[last].tiles)), 4*256)
		data, err := p.Encode()
		require.NoError(t, err)
		require.Len(t, data, p.Size())
		fixed, err := Uniform(x, 4*256)
		require.NoError(t, err)
		require.Less(t, len(data), len(fixed))
		got, err := DecodeSegmentedInt32Range(data, len(x), 8187, 8301)
		require.NoError(t, err)
		require.Equal(t, x[8187:8301], got)
	}
}

func TestBudgetedDeltaPreservesWinner(t *testing.T) {
	for _, n := range []int{257, 511, 512, 1025, 9601} {
		for shift := range 9 {
			values := make([]int32, n)
			for i := range values {
				values[i] = int32(i*i%197-98) << shift
			}
			payload, err := Encode(values)
			require.NoError(t, err)
			for _, budget := range []int{len(payload), len(payload) + 1, math.MaxInt} {
				candidate, err := EncodeIfSmaller(values, budget)
				require.NoError(t, err)
				if budget == len(payload) {
					require.Nil(t, candidate)
				} else {
					require.Equal(t, payload, candidate)
				}
			}
		}
	}
}
