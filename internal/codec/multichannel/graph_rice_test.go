package multichannel

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGraphRiceInt16RoundTripAndParentSelection(t *testing.T) {
	const (
		n  = 1536
		ch = 5
	)
	channels := make([][]int16, ch)
	ids := make([]uint16, ch)
	for c := 0; c < ch; c++ {
		ids[c] = uint16(c)
		channels[c] = make([]int16, n)
	}
	for i := 0; i < n; i++ {
		base := int16(1000 + i/3 + (i%17 - 8))
		channels[0][i] = base
		for c := 1; c < ch; c++ {
			channels[c][i] = channels[c-1][i] + int16((i+c)%3-1)
		}
	}

	graph, err := EncodeGraphRiceInt16(channels, ids, 512)
	require.NoError(t, err)
	require.Equal(t, graphRiceFramedMagic, string(graph[:4]))
	ref, err := EncodeMCRiceInt16(channels, ids, 512)
	require.NoError(t, err)
	assert.NotEmpty(t, ref)

	for c := 0; c < ch; c++ {
		got, err := DecodeGraphRiceInt16Channel(graph, c, 0, n)
		require.NoError(t, err)
		assert.Equal(t, channels[c], got)

		part, err := DecodeGraphRiceInt16Channel(graph, c, 400, 777)
		require.NoError(t, err)
		assert.Equal(t, channels[c][400:777], part)
	}
}

func TestGraphRiceInt24RoundTrip(t *testing.T) {
	const n = 768
	ch0 := make([]int32, n)
	ch1 := make([]int32, n)
	ch2 := make([]int32, n)
	for i := 0; i < n; i++ {
		ch0[i] = int32(500_000 + i*7 + i%13)
		ch1[i] = ch0[i] + int32((i%5)-2)
		ch2[i] = ch1[i] + int32((i%3)-1)
	}

	blob, err := EncodeGraphRiceInt24([][]int32{ch0, ch1, ch2}, []uint16{10, 11, 12}, 256)
	require.NoError(t, err)

	got0, err := DecodeGraphRiceInt24Channel(blob, 0, 0, n)
	require.NoError(t, err)
	got1, err := DecodeGraphRiceInt24Channel(blob, 1, 100, 240)
	require.NoError(t, err)
	got2, err := DecodeGraphRiceInt24Channel(blob, 2, 0, n)
	require.NoError(t, err)
	assert.Equal(t, ch0, got0)
	assert.Equal(t, ch1[100:240], got1)
	assert.Equal(t, ch2, got2)
}

func TestGraphRiceLearnsLinearChannelScale(t *testing.T) {
	const n = 2048
	channels := make([][]int16, 3)
	for ch := range channels {
		channels[ch] = make([]int16, n)
	}
	for i := 0; i < n; i++ {
		base := int16((i*37)%2000 - 1000)
		channels[0][i] = base
		channels[1][i] = 2*base + int16(i%3-1)
		channels[2][i] = -base/2 + int16(i%5-2)
	}
	bundle, err := EncodeGraphRiceInt16(channels, []uint16{1, 2, 3}, 256)
	require.NoError(t, err)
	hdr, err := parseGraphRiceFrame(firstGraphRiceFrame(t, bundle), GraphRiceHeader{})
	require.NoError(t, err)
	assert.InDelta(t, 2*GraphCoeffOne, hdr.CoefficientsQ12[1], 8)
	assert.InDelta(t, -GraphCoeffOne/2, hdr.CoefficientsQ12[2], 8)
	for ch := range channels {
		got, err := DecodeGraphRiceInt16Channel(bundle, ch, 111, 1900)
		require.NoError(t, err)
		assert.Equal(t, channels[ch][111:1900], got)
	}
}

func TestGraphRiceInt24LargeMontageBounded(t *testing.T) {
	const (
		nCh     = 67
		n       = 2560
		timeout = 5 * time.Second
	)
	channels := make([][]int32, nCh)
	ids := make([]uint16, nCh)
	for c := 0; c < nCh; c++ {
		ids[c] = uint16(c)
		channels[c] = make([]int32, n)
		for i := 0; i < n; i++ {
			base := int32(100_000 + i*3 + (i%19 - 9))
			channels[c][i] = base + int32(c*7) + int32((i+c)%5-2)
		}
	}

	start := time.Now()
	blob, err := EncodeGraphRiceInt24(channels, ids, 1000)
	elapsed := time.Since(start)
	require.NoError(t, err)
	require.Less(t, elapsed, timeout, "67ch GraphRice encode should stay O(n路K), got %v", elapsed)
	t.Logf("67ch脳%d GraphRice encode: %v (%d bytes)", n, elapsed, len(blob))

	hdr, err := parseGraphRiceFrame(firstGraphRiceFrame(t, blob), GraphRiceHeader{})
	require.NoError(t, err)
	assert.Equal(t, grrbNoParent, hdr.Parents[0])
	// Adjacent-correlated channels should pick a recent parent within the window.
	for c := 1; c < nCh; c++ {
		p := hdr.Parents[c]
		if p == grrbNoParent {
			continue
		}
		assert.True(t, p == 0 || (int(p) >= c-graphRiceParentWindow && int(p) < c),
			"channel %d parent %d outside window", c, p)
	}

	for _, c := range []int{0, 1, 8, 33, 66} {
		got, err := DecodeGraphRiceInt24Channel(blob, c, 0, n)
		require.NoError(t, err, "ch %d", c)
		assert.Equal(t, channels[c], got, "ch %d", c)
	}
}

func firstGraphRiceFrame(t *testing.T, bundle []byte) []byte {
	t.Helper()
	require.GreaterOrEqual(t, len(bundle), graphRiceFramedHeader+8+4)
	require.Equal(t, graphRiceFramedMagic, string(bundle[:4]))
	size := int(binary.LittleEndian.Uint32(bundle[graphRiceFramedHeader+4 : graphRiceFramedHeader+8]))
	start := graphRiceFramedHeader + 8
	require.LessOrEqual(t, start+size, len(bundle)-4)
	return bundle[start : start+size]
}

func TestGraphRiceDynamicParentFramesRoundTrip(t *testing.T) {
	const n = 4096
	channels := make([][]int16, 3)
	for channel := range channels {
		channels[channel] = make([]int16, n)
	}
	for i := 0; i < n; i++ {
		channels[0][i] = int16((i*17)%2000 - 1000)
		channels[1][i] = int16((i*29)%1800 - 900)
		if i < n/2 {
			channels[2][i] = channels[0][i] + int16(i%3-1)
		} else {
			channels[2][i] = channels[1][i] + int16(i%3-1)
		}
	}
	payload, err := EncodeGraphRiceInt16(channels, []uint16{0, 1, 2}, 512)
	require.NoError(t, err)
	require.Equal(t, graphRiceFramedMagic, string(payload[:4]))
	for channel := range channels {
		got, err := DecodeGraphRiceInt16Channel(payload, channel, 333, 3777)
		require.NoError(t, err)
		require.Equal(t, channels[channel][333:3777], got)
	}
}

func TestGraphRiceRejectsUnframedGRRB(t *testing.T) {
	frame, err := encodeGraphRiceFrame([][]int32{{1, 2, 3}, {1, 2, 4}}, []uint16{0, 1}, 24, 256, StandardGraph)
	require.NoError(t, err)
	_, err = DecodeGraphRiceInt24Channel(frame, 0, 0, 3)
	require.ErrorContains(t, err, "only GRF2")
}

// Fingerprints include the sparse Rice payloads inside each graph frame.
func TestGraphRiceEncodingGolden(t *testing.T) {
	for _, config := range []struct {
		samples, rate int
		digest        string
	}{
		{256, 256, "37062b5604ff136a4428a74776390cd4b67ed190f0a895ea514f2a90d92ff380"},
		{769, 512, "5f4007f315544a8fb1cefa5279d85a8d2a660071d39a0c20074f23145ae5f1ee"},
		{2049, 2048, "2b1cc295b2194d918138c5dc0b4f2dea807d73e5a6e68e2fe8e354b87698fbc0"},
	} {
		channels := make([][]int32, 12)
		ids := make([]uint16, len(channels))
		for ch := range channels {
			ids[ch] = uint16(ch + 10)
			channels[ch] = make([]int32, config.samples)
			for i := range channels[ch] {
				base := int32((i*7919)%20000 - 10000)
				channels[ch][i] = base*int32(ch%3-1) + int32((i+ch)%7-3)
				if ch%4 == 0 {
					channels[ch][i] = int32((i*(97+ch*41))%65535 - 32768)
				}
			}
		}
		payload, err := EncodeGraphRiceInt24(channels, ids, float64(config.rate))
		require.NoError(t, err)
		digest := fmt.Sprintf("%x", sha256.Sum256(payload))
		require.Equal(t, config.digest, digest)
		for ch := range channels {
			got, err := DecodeGraphRiceInt24Channel(payload, ch, 0, config.samples)
			require.NoError(t, err)
			require.Equal(t, channels[ch], got)
		}
	}
}

func TestGraphRiceBatchChannels(t *testing.T) {
	x := make([][]int32, 5)
	for c := range x {
		x[c] = make([]int32, 1234)
		for i := range x[c] {
			x[c][i] = int32((i*9973+c*731)%170003 - 85001)
			if c > 1 {
				x[c][i] = -2*x[(i/256)%2][i] + int32(c)
			}
		}
	}
	data, err := EncodeGraphRiceInt24(x, []uint16{2, 8, 11, 19, 42}, 256)
	require.NoError(t, err)
	ids := []int{4, 2, 4, 0}
	got, err := DecodeGraphRiceInt24Channels(data, ids, 203, 1191)
	require.NoError(t, err)
	for i, c := range ids {
		require.Equal(t, x[c][203:1191], got[i])
	}
	got[0][0]++
	require.NotEqual(t, got[0][0], got[2][0])
	for _, c := range []int{-1, 5} {
		_, err = DecodeGraphRiceInt24Channels(data, []int{1, c}, 1, 11)
		require.Error(t, err)
	}
	data[len(data)-1] ^= 1
	_, err = DecodeGraphRiceInt24Channels(data, ids, 0, 256)
	require.Error(t, err)
}

func TestGraphRiceConcurrentRangeOwnership(t *testing.T) {
	const n = 1543
	ids := []uint16{1, 4, 7, 10}
	x := make([][]int16, len(ids))
	for ch := range x {
		x[ch] = make([]int16, n)
		for i := range x[ch] {
			x[ch][i] = int16(i*173 + ch*13 + i%(ch+1))
		}
	}
	data, err := EncodeGraphRiceInt16(x, ids, 256)
	require.NoError(t, err)
	for worker := 0; worker < 4; worker++ {
		t.Run(fmt.Sprint(worker), func(t *testing.T) {
			t.Parallel()
			indices := []int{3, worker, 3}
			got, err := DecodeGraphRiceInt16Channels(data, indices, 111, n-1)
			require.NoError(t, err)
			for i := 0; i < 8; i++ {
				_, err := DecodeGraphRiceInt16Channels(data, []int{worker, len(ids)}, 0, n)
				require.Error(t, err)
				part, err := DecodeGraphRiceInt16Channel(data, worker, i*165, i*165+221)
				require.NoError(t, err)
				require.Equal(t, x[worker][i*165:i*165+221], part)
				clear(part)
			}
			for i, ch := range indices {
				require.Equal(t, x[ch][111:n-1], got[i])
			}
			got[0][0]++
			require.NotEqual(t, got[0][0], got[2][0])
		})
	}
}

func TestArchiveGraphDistantInvertedParent(t *testing.T) {
	const n = 2061
	x := make([][]int16, 19)
	ids := make([]uint16, len(x))
	state := uint32(9)
	for ch := range x {
		ids[ch] = uint16(ch)
		x[ch] = make([]int16, n)
		for i := range x[ch] {
			state = state*1664525 + 1013904223
			x[ch][i] = int16(state>>17) - 16384
		}
	}
	for i := range x[18] {
		x[18][i] = -x[2][i]
	}
	require.NotContains(t, GraphParents(x, 18, StandardGraph), 2)
	require.Equal(t, 2, GraphParents(x, 18, ArchiveGraph)[0])
	compact, err := EncodeGraphRiceInt16WithSearch(x, ids, 160, ArchiveGraph)
	require.NoError(t, err)
	standard, err := EncodeGraphRiceInt16(x, ids, 160)
	require.NoError(t, err)
	require.Less(t, len(compact), len(standard))
	require.EqualValues(t, 3, binary.LittleEndian.Uint16(compact[6:]))
	h, err := parseGraphRiceFrame(firstGraphRiceFrame(t, compact), GraphRiceHeader{})
	require.NoError(t, err)
	require.EqualValues(t, 1024, h.NumSamples)
	require.EqualValues(t, 2, h.Parents[18])
	require.Equal(t, -GraphCoeffOne, h.CoefficientsQ12[18])
	got, err := DecodeGraphRiceInt16Channels(compact, []int{18, 2}, 1013, n)
	require.NoError(t, err)
	require.Equal(t, x[18][1013:], got[0])
	require.Equal(t, x[2][1013:], got[1])
}

func TestArchiveGraphFitsGainAcrossDCOffsets(t *testing.T) {
	const n = 2421
	x := [][]int16{make([]int16, n), make([]int16, n)}
	state := uint32(11)
	for i := range n {
		state = state*1664525 + 1013904223
		v := int16(state>>21) - 1024
		x[0][i] = 12000 + v
		x[1][i] = 9000 - 2*v
	}
	ids := []uint16{13, 7}
	// Use identical frame lengths so only the regression choices change.
	standard, err := EncodeGraphRiceInt16WithSearch(x, ids, 1024, StandardGraph)
	require.NoError(t, err)
	archive, err := EncodeGraphRiceInt16WithSearch(x, ids, 1024, ArchiveGraph)
	require.NoError(t, err)
	require.Less(t, len(archive), len(standard))
	h, err := parseGraphRiceFrame(firstGraphRiceFrame(t, archive), GraphRiceHeader{})
	require.NoError(t, err)
	require.EqualValues(t, 0, h.Parents[1])
	require.Equal(t, -2*GraphCoeffOne, h.CoefficientsQ12[1])
	got, err := DecodeGraphRiceInt16Channels(archive, []int{1, 0}, 1018, n)
	require.NoError(t, err)
	require.Equal(t, x[1][1018:], got[0])
	require.Equal(t, x[0][1018:], got[1])
}

func TestGraphRiceUnsignedParent(t *testing.T) {
	const last = 32769
	ids := make([]uint16, last+1)
	values := make([][]int16, last+1)
	for i := range values {
		ids[i] = uint16(i)
		values[i] = make([]int16, 32)
	}
	for i := range values[last] {
		values[last][i] = int16(i * i * 473)
		values[last-1][i] = values[last][i]
	}
	data, err := EncodeGraphRiceInt16(values, ids, 256)
	require.NoError(t, err)
	header, err := parseGraphRiceFrame(firstGraphRiceFrame(t, data), GraphRiceHeader{})
	require.NoError(t, err)
	require.EqualValues(t, last-1, header.Parents[last])
	got, err := DecodeGraphRiceInt16Channel(data, last, 0, 32)
	require.NoError(t, err)
	require.Equal(t, values[last], got)
}
