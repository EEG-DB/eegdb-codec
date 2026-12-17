package columnar

import (
	"encoding/binary"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/stretchr/testify/require"
)

func TestRankedOffsetsEscapesAndBudget(t *testing.T) {
	// 30 gaps take 8 bytes, with two unused slots in the final tag byte.
	// Include the shortest escape (minimum+3) and a multi-byte escape.
	var levels [31]int32
	for i := 1; i < len(levels); i++ {
		levels[i] = levels[i-1] + 71 + int32(i%4)
	}
	levels[30] = 65535
	for _, lo := range []int32{-1 << 23, 1<<23 - 65536, -32768} {
		x := make([]int32, 2053)
		state := uint32(43511)
		for i := range x {
			state = 1664525*state + 1013904223
			x[i] = lo + levels[(state>>10)%31]
		}
		payload := RankedIfSmaller(x, 3*len(x))
		require.NotEmpty(t, payload)
		require.Equal(t, []byte{1, rankedMode, 31}, payload[:3])
		require.Nil(t, RankedIfSmaller(x, len(payload)-1))
		require.Nil(t, RankedIfSmaller(x, len(payload)))
		require.Equal(t, payload, RankedIfSmaller(x, len(payload)+1))
		for _, r := range [][2]int{{0, len(x)}, {7, 7}, {17, 45}, {510, 2049}, {2052, 2053}} {
			got, err := Decode24(payload, len(x), r[0], r[1])
			require.NoError(t, err)
			require.Equal(t, x[r[0]:r[1]], got)
		}
		_, err := Decode16(payload, len(x), 1, 13)
		if lo == -32768 {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
		x[1] = lo + 65536
		require.Nil(t, RankedIfSmaller(x, len(x)*3))
	}
}

func TestRankedCorruptDictionary(t *testing.T) {
	// Include a valid embedded stream in malformed dictionaries so that
	// accidental acceptance cannot be hidden by a missing Rice header.
	codes, err := rice.EncodePredictiveRiceInt16(make([]int16, 256))
	require.NoError(t, err)
	dict := func(size, first, gap uint64, tags ...byte) []byte {
		out := binary.AppendUvarint([]byte{1, rankedMode}, size)
		out = binary.AppendUvarint(out, first)
		out = binary.AppendUvarint(out, gap)
		return append(out, tags...)
	}
	valid := dict(2, 0, 73, 0)
	full := append(valid[:len(valid):len(valid)], codes...)
	got, err := Decode24(full, 256, 1, 17)
	require.NoError(t, err)
	require.Equal(t, make([]int32, 16), got)
	for i := 0; i < len(full); i++ {
		_, err := Decode24(full[:i], 256, 1, 17)
		require.Error(t, err, "truncated to %d", i)
	}
	for _, bad := range [][]byte{
		dict(1, 0, 73), dict(257, 0, 73), dict(4097, 0, 1), dict(2, 1<<24, 1, 0),
		dict(2, 0, 0, 0), dict(2, 0, 65536, 0), dict(2, 0, 65535, 1), dict(2, 0, 73, 4),
		dict(2, 0, 73, 3, 0x80, 0x80, 4), dict(2, mapped(1<<23-1), 1, 0),
		dict(3, 0, 32768, 0), dict(2, 0, 73, 3, 255, 255, 255, 255, 255, 255, 255, 255, 255, 255),
	} {
		_, err = Decode24(append(bad, codes...), 256, 1, 17)
		require.ErrorIs(t, err, errRank)
	}
	for _, invalid := range []int16{-1, 2, 32767} {
		ranks := make([]int16, 256)
		ranks[55] = invalid
		payload, err := rice.EncodePredictiveRiceInt16(ranks)
		require.NoError(t, err)
		_, err = Decode24(append(valid, payload...), 256, 54, 56)
		require.ErrorIs(t, err, errRank)
	}
}
