package multichannel

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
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
	hdr, err := parseGraphRiceFrame(firstGraphRiceFrame(t, bundle))
	require.NoError(t, err)
	assert.InDelta(t, 2*graphCoeffOne, hdr.CoefficientsQ12[1], 8)
	assert.InDelta(t, -graphCoeffOne/2, hdr.CoefficientsQ12[2], 8)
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

	hdr, err := parseGraphRiceFrame(firstGraphRiceFrame(t, blob))
	require.NoError(t, err)
	assert.Equal(t, int16(-1), hdr.Parents[0])
	// Adjacent-correlated channels should pick a recent parent within the window.
	for c := 1; c < nCh; c++ {
		p := hdr.Parents[c]
		if p == grrbNoParent {
			continue
		}
		assert.True(t, p == 0 || (p >= int16(c-graphRiceParentWindow) && p < int16(c)),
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
	frame, err := encodeGraphRiceFrame([][]int32{{1, 2, 3}, {1, 2, 4}}, []uint16{0, 1}, 24, 256)
	require.NoError(t, err)
	_, err = DecodeGraphRiceInt24Channel(frame, 0, 0, 3)
	require.ErrorContains(t, err, "only GRF2")
}

func TestGraphRiceEncodingGolden(t *testing.T) {
	for _, config := range []struct {
		samples, rate int
		digest        string
	}{
		{256, 256, "ee6114de1f809511b0523e195884223fe5aa456cadf330093c646161f68b07f1"}, {769, 512, "6d7693ef1fb2f9894cda4a48b9a7e0d0b6413751fa95050e0d097c71c49e5978"}, {2049, 2048, "4db936c749e331e1734cb14454e92a321a4cbfd6fbe62657336c06570a746837"},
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
		// Preserve the legacy byte fingerprints and verify old streams still decode.
		payload, err := encodeGraphRiceFramedModels(channels, ids, 24, float64(config.rate), false)
		require.NoError(t, err)
		digest := fmt.Sprintf("%x", sha256.Sum256(payload))
		require.Equal(t, config.digest, digest)
		mixed, err := EncodeGraphRiceInt24(channels, ids, float64(config.rate))
		require.NoError(t, err)
		require.LessOrEqual(t, len(mixed), len(payload))
		for ch := range channels {
			got, err := DecodeGraphRiceInt24Channel(payload, ch, 0, config.samples)
			require.NoError(t, err)
			require.Equal(t, channels[ch], got)
			got, err = DecodeGraphRiceInt24Channel(mixed, ch, 1, config.samples-1)
			require.NoError(t, err)
			require.Equal(t, channels[ch][1:config.samples-1], got)
		}
	}
}

func TestGraphRiceFrameVersionsAndCompactValidation(t *testing.T) {
	chs := make([][]int32, 3)
	for ch := range chs {
		chs[ch] = make([]int32, 1024)
		for i := range chs[ch] {
			chs[ch][i] = int32(100000*math.Sin(float64(i)*0.13)) + int32(ch*(i%3))
		}
	}
	ids := []uint16{12, 14, 19}
	legacy, err := encodeGraphRiceFrameModels(chs, ids, 24, 1024, false)
	require.NoError(t, err)
	v2 := append([]byte(nil), legacy...)
	v2[4] = 2
	hoff := grrbHeaderSize(len(chs)) - 4
	binary.LittleEndian.PutUint32(v2[hoff:hoff+4], crc32.ChecksumIEEE(v2[:hoff]))
	binary.LittleEndian.PutUint32(v2[len(v2)-4:], crc32.ChecksumIEEE(v2[:len(v2)-4]))
	compact, err := encodeGraphRiceFrame(chs, ids, 24, 1024)
	require.NoError(t, err)
	require.Equal(t, byte(3), compact[4])
	hdr, err := parseGraphRiceFrame(compact)
	require.NoError(t, err)
	require.Equal(t, ids, hdr.ChannelIDs)
	usesLPC := false
	for _, p := range hdr.Payloads {
		usesLPC = usesLPC || string(p[:4]) == "ELPC"
	}
	require.True(t, usesLPC)
	require.Less(t, len(compact), len(legacy))
	for _, frame := range [][]byte{legacy, v2, compact} {
		for ch := range chs {
			got, err := decodeGraphRiceFrameChannel(frame, ch, 11, 1001)
			require.NoError(t, err)
			require.Equal(t, chs[ch][11:1001], got)
		}
	}
	for length := 0; length < len(compact); length++ {
		_, err := parseGraphRiceFrame(compact[:length])
		require.Error(t, err)
	}
	bad := append([]byte(nil), compact...)
	binary.LittleEndian.PutUint32(bad[20:24], ^uint32(0)) // impossible first payload size
	compactHeader := grrbHeaderFixedSize
	for _, parent := range hdr.Parents {
		compactHeader += 8
		if parent != grrbNoParent {
			compactHeader += 4
		}
	}
	binary.LittleEndian.PutUint32(bad[compactHeader:compactHeader+4], crc32.ChecksumIEEE(bad[:compactHeader]))
	binary.LittleEndian.PutUint32(bad[len(bad)-4:], crc32.ChecksumIEEE(bad[:len(bad)-4]))
	_, err = parseGraphRiceFrame(bad)
	require.Error(t, err)
}
