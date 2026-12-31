package deltabp

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSegmentedInt16RoundTrip(t *testing.T) {
	samples := make([]int16, 1000)
	samples[0] = 100
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int16((i%5)-2)
	}
	enc, err := Uniform(samples, 250)
	require.NoError(t, err)
	assert.True(t, segment.IsDeltaPayload(enc))

	got, err := DecodeSegmentedInt16(enc, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestSegmentedInt32RoundTrip(t *testing.T) {
	samples := make([]int32, 1000)
	for i := range samples {
		samples[i] = int32(i * 3)
	}
	enc, err := Uniform(samples, 250)
	require.NoError(t, err)
	assert.True(t, segment.IsDeltaPayload(enc))

	got, err := DecodeSegmentedInt32(enc, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestSegmentedInt16RangeDecodeSkipsSegments(t *testing.T) {
	const seg = 100
	samples := make([]int16, 1000)
	for i := range samples {
		samples[i] = int16(i)
	}
	enc, err := Uniform(samples, seg)
	require.NoError(t, err)

	full, err := DecodeSegmentedInt16Range(enc, len(samples), 0, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, full)

	mid, err := DecodeSegmentedInt16Range(enc, len(samples), 250, 350)
	require.NoError(t, err)
	assert.Equal(t, samples[250:350], mid)
}

func TestSingleSegmentPayloadDecodes(t *testing.T) {
	samples := []int16{10, 11, 12, 13}
	payload, err := DeltaBitPackCompress(samples)
	require.NoError(t, err)
	got, err := DecodeSegmentedInt16(payload, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestSegmentedSizeCountsPaddingAndINT24Warmups(t *testing.T) {
	x := []int16{0, 0, 0, 1, 2, 3, 32767, -32768, 1, 1, 1}
	y := []int32{-8388608, 8388607, 3, 4, 3, 3, 3, 1, 1}
	for _, n := range []int{0, 1, 2, 3, 4, 9, 11, 12} {
		b, err := Uniform(x, n)
		require.NoError(t, err)
		require.Equal(t, len(b), analyze(x, n, 1, nil))
		b, err = Uniform(y, n)
		require.NoError(t, err)
		require.Equal(t, len(b), analyze(y, n, 1, nil))
	}
}

func TestSegmentCountsAndTrailingData(t *testing.T) {
	a, err := Uniform([]int16{1, 2, 3, 4, 5, 6, 7, 8}, 4)
	require.NoError(t, err)
	b, err := Uniform([]int32{1, 2, 3, 4, 5, 6, 7, 8}, 4)
	require.NoError(t, err)
	for _, n := range []int{7, 9} {
		_, err = DecodeSegmentedInt16(a, n)
		require.Error(t, err)
		_, err = DecodeSegmentedInt32Range(b, n, 0, 2)
		require.Error(t, err)
	}
	_, err = DecodeSegmentedInt16(append(a, 0), 8)
	require.Error(t, err)
	b[16] = 34
	_, err = DecodeSegmentedInt32Range(b, 8, 5, 6)
	require.Error(t, err)
}

func TestDeltaRangeAcrossWideSeeds(t *testing.T) {
	x := []int32{-1 << 31, 1<<31 - 1, -9, 0, 1, 1, 1, -3, 1 << 30, 17, 19}
	for _, size := range []int{3, 5, len(x)} {
		b, err := Uniform(x, size)
		require.NoError(t, err)
		for i := range x {
			for j := i + 1; j <= len(x); j++ {
				got, err := DecodeSegmentedInt32Range(b, len(x), i, j)
				require.NoError(t, err)
				require.Equal(t, x[i:j], got)
				require.Equal(t, len(got), cap(got))
			}
		}
	}
}

func TestSparseDirectoryTail(t *testing.T) {
	const n = 65539
	samples := make([]int16, n)
	for i := range samples {
		samples[i] = int16(i * 97)
	}
	data, err := Uniform(samples, 1)
	require.NoError(t, err)
	dir, err := NewDirectory(data, n, false)
	require.NoError(t, err)
	require.LessOrEqual(t, len(dir), 65536)
	require.Greater(t, len(dir), 1)
	got, err := ReadIndexed[int16](data, n, n-6, n, dir)
	require.NoError(t, err)
	require.Equal(t, samples[n-6:], got)
}
