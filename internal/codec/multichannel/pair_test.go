package multichannel

import (
	"encoding/binary"
	"hash/crc32"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestArchiveGraphJoint(t *testing.T) {
	const n = 2421
	x := [][]int16{make([]int16, n), make([]int16, n), make([]int16, n)}
	rng := rand.New(rand.NewSource(14))
	for i := range n {
		x[0][i], x[1][i] = int16(rng.Intn(6001)-3000), int16(rng.Intn(6001)-3000)
		x[2][i] = 11000 + x[0][i] - x[1][i]
		if i >= 1024 && i < 2048 {
			x[2][i] = x[0][i]
		}
	}
	ids := []uint16{1, 2, 3}
	standard, err := EncodeGraphRiceInt16(x, ids, 1024)
	require.NoError(t, err)
	archive, err := EncodeGraphRiceInt16WithSearch(x, ids, 1024, ArchiveGraph)
	require.NoError(t, err)
	t.Logf("standard %d bytes, archive %d bytes", len(standard), len(archive))
	require.Less(t, len(archive), len(standard))
	frame := firstGraphRiceFrame(t, archive)
	h, err := parseGraphRiceFrame(frame, GraphRiceHeader{})
	require.NoError(t, err)
	require.Len(t, h.Pairs, 3)
	require.Equal(t, GraphPair{0, 1, GraphCoeffOne, -GraphCoeffOne}, h.Pairs[2])
	got, err := DecodeGraphRiceInt16Channel(archive, 2, 1018, n)
	require.NoError(t, err)
	require.Equal(t, x[2][1018:], got)
	for _, mutation := range [][2]int{{10, 3}, {10, 1}, {14, 0}, {12, 0}} {
		data := append([]byte(nil), frame...)
		entry := grrbHeaderFixedSize + 2*grrbEntrySize
		hdrEnd := entry + grrbEntrySize
		binary.LittleEndian.PutUint16(data[entry+mutation[0]:], uint16(mutation[1]))
		binary.LittleEndian.PutUint32(data[hdrEnd:], crc32.ChecksumIEEE(data[:hdrEnd]))
		binary.LittleEndian.PutUint32(data[len(data)-4:], crc32.ChecksumIEEE(data[:len(data)-4]))
		_, err := parseGraphRiceFrame(data, GraphRiceHeader{})
		require.ErrorContains(t, err, "joint")
	}
}

func TestArchiveGraphJointDependencyBound(t *testing.T) {
	const n = 256
	ids := make([]uint16, graphMaxDependencies+1)
	x := make([][]int16, len(ids))
	rng := rand.New(rand.NewSource(50))
	for j := range x {
		ids[j] = uint16(j)
		x[j] = make([]int16, n)
		for i := range n {
			if j < 2 {
				x[j][i] = int16(rng.Intn(2001) - 1000)
			} else {
				x[j][i] = x[j-1][i] + x[0][i]
			}
		}
	}
	data, err := EncodeGraphRiceInt16WithSearch(x, ids, n, ArchiveGraph)
	require.NoError(t, err)
	got, err := DecodeGraphRiceInt16Channel(data, len(x)-1, 79, n)
	require.NoError(t, err)
	require.Equal(t, x[len(x)-1][79:], got)
	frame := firstGraphRiceFrame(t, data)
	require.Equal(t, byte(graphPairVersion), frame[4])
	// Forge a frame that depends on all prior channels, keeping both CRCs
	// valid so that the dependency check itself must reject it.
	for j := 1; j < len(x); j++ {
		e := frame[grrbHeaderFixedSize+j*grrbEntrySize:]
		binary.LittleEndian.PutUint16(e[2:], uint16(j-1))
		binary.LittleEndian.PutUint16(e[10:], 0)
		binary.LittleEndian.PutUint32(e[12:], uint32(GraphCoeffOne))
		if j == 2 {
			binary.LittleEndian.PutUint16(e[10:], 1)
			binary.LittleEndian.PutUint16(e[14:], uint16(GraphCoeffOne))
		}
	}
	end := grrbHeaderFixedSize + len(x)*grrbEntrySize
	binary.LittleEndian.PutUint32(frame[end:], crc32.ChecksumIEEE(frame[:end]))
	binary.LittleEndian.PutUint32(frame[len(frame)-4:], crc32.ChecksumIEEE(frame[:len(frame)-4]))
	_, err = parseGraphRiceFrame(frame, GraphRiceHeader{})
	require.ErrorContains(t, err, "dependencies")
}

func TestGraphSharedDependencies(t *testing.T) {
	root := ownDependency(0)
	a, b := root.merge(ownDependency(1)), root.merge(ownDependency(63))
	require.Equal(t, 3, a.merge(b).count())
	require.Equal(t, 5, a.merge(b).merge(ownDependency(64)).merge(ownDependency(81)).count())
}

func TestGraphProductRounding(t *testing.T) {
	for x := int64(-8193); x <= 8193; x++ {
		want := int32((x + 2048) / 4096)
		if x < 0 {
			want = -int32((-x + 2048) / 4096)
		}
		if got := roundGraphProduct(x); got != want {
			t.Fatalf("round(%d) = %d, want %d", x, got, want)
		}
	}
}
