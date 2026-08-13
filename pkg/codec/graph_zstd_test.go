package codec

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGraphZstdInt16RoundTripAndRange(t *testing.T) {
	const n = 1537
	channels := make([][]int16, 8)
	ids := make([]uint16, len(channels))
	for ch := range channels {
		ids[ch] = uint16(10 + ch)
		channels[ch] = make([]int16, n)
		for i := range channels[ch] {
			base := 5000*math.Sin(2*math.Pi*10*float64(i)/256) + 700*math.Sin(2*math.Pi*2*float64(i)/256)
			channels[ch][i] = int16(math.Round(base*(1+.02*float64(ch)))) + int16((i+ch)%7-3)
		}
	}
	bundle, err := EncodeGraphZstdInt16(channels, ids, 256)
	require.NoError(t, err)
	h, err := ParseGraphZstd(bundle)
	require.NoError(t, err)
	assert.Equal(t, uint8(16), h.BitsPerSample)
	assert.Greater(t, len(h.Segments), 1)
	for ch := range channels {
		got, err := DecodeGraphZstdInt16Channel(bundle, ch, 0, n)
		require.NoError(t, err)
		assert.Equal(t, channels[ch], got)
		part, err := DecodeGraphZstdInt16Channel(bundle, ch, 243, 901)
		require.NoError(t, err)
		assert.Equal(t, channels[ch][243:901], part)
	}
}

func TestGraphZstdInt24RoundTripExtremes(t *testing.T) {
	channels := [][]int32{
		{-8388608, 8388607, -1, 0, 1, 7000000, -7000000},
		{8388607, -8388608, 1, 0, -1, -7000000, 7000000},
		{0, 1, 2, 3, 4, 5, 6},
	}
	bundle, err := EncodeGraphZstdInt24(channels, []uint16{1, 2, 3}, 2)
	require.NoError(t, err)
	for ch := range channels {
		got, err := DecodeGraphZstdInt24Channel(bundle, ch, 0, len(channels[ch]))
		require.NoError(t, err)
		assert.Equal(t, channels[ch], got)
	}
}

func TestGraphZstdRejectsCorruption(t *testing.T) {
	channels := [][]int16{{1, 2, 3, 4}, {2, 3, 4, 5}}
	bundle, err := EncodeGraphZstdInt16(channels, []uint16{1, 2}, 2)
	require.NoError(t, err)
	bundle[len(bundle)/2] ^= 0x80
	_, err = ParseGraphZstd(bundle)
	assert.Error(t, err)
}
