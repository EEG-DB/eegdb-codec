package codec

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/klauspost/compress/zstd"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newGraphZstdTestEncoder(t *testing.T) *zstd.Encoder {
	t.Helper()
	encoder, err := zstd.NewWriter(nil,
		zstd.WithEncoderLevel(zstd.SpeedBetterCompression),
		zstd.WithEncoderConcurrency(1),
		zstd.WithLowerEncoderMem(true))
	require.NoError(t, err)
	t.Cleanup(func() { encoder.Close() })
	return encoder
}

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
	assert.LessOrEqual(t, h.SegmentSamples, uint32(8*256))
	all, err := DecodeGraphZstdInt16AllChannels(bundle, 243, 901)
	require.NoError(t, err)
	require.Len(t, all, len(channels))
	for ch := range channels {
		got, err := DecodeGraphZstdInt16Channel(bundle, ch, 0, n)
		require.NoError(t, err)
		assert.Equal(t, channels[ch], got)
		part, err := DecodeGraphZstdInt16Channel(bundle, ch, 243, 901)
		require.NoError(t, err)
		assert.Equal(t, channels[ch][243:901], part)
		assert.Equal(t, channels[ch][243:901], all[ch])
	}
}

func TestGraphZstdAdaptiveSegmentsNeverExceedFixedFourSecondBundle(t *testing.T) {
	const (
		n          = 4096
		sampleRate = 256
	)
	channels := make([][]int32, 12)
	ids := make([]uint16, len(channels))
	for ch := range channels {
		ids[ch] = uint16(ch + 1)
		channels[ch] = make([]int32, n)
		for i := range channels[ch] {
			base := 5000*math.Sin(2*math.Pi*10*float64(i)/sampleRate) + 700*math.Sin(2*math.Pi*2*float64(i)/sampleRate)
			channels[ch][i] = int32(math.Round(base*(1+.02*float64(ch)))) + int32((i+ch)%7-3)
		}
	}
	parents, coefficients := chooseGraphZstdParents(channels, 16)
	encoder := newGraphZstdTestEncoder(t)
	noParents, noCoefficients := make([]int16, len(channels)), make([]int32, len(channels))
	for ch := range noParents {
		noParents[ch] = grrbNoParent
	}
	fixedGraph, err := encodeGraphZstdBundle(channels, ids, 16, sampleRate, 4*sampleRate, parents, coefficients, encoder)
	require.NoError(t, err)
	fixedTemporal, err := encodeGraphZstdBundle(channels, ids, 16, sampleRate, 4*sampleRate, noParents, noCoefficients, encoder)
	require.NoError(t, err)
	legacy, err := DecodeGraphZstdInt16Channel(fixedTemporal, 3, 137, 901)
	require.NoError(t, err)
	expectedLegacy := make([]int16, 901-137)
	for i, value := range channels[3][137:901] {
		expectedLegacy[i] = int16(value)
	}
	assert.Equal(t, expectedLegacy, legacy)
	adaptive, err := encodeGraphZstd(channels, ids, 16, sampleRate)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(adaptive), min(len(fixedGraph), len(fixedTemporal)))

	h, err := ParseGraphZstd(adaptive)
	require.NoError(t, err)
	assert.Equal(t, uint8(graphZstdVersion), h.Version)
	assert.Contains(t, []uint32{2 * sampleRate, 4 * sampleRate, 8 * sampleRate}, h.SegmentSamples)
	t.Logf("fixed=%d adaptive=%d segment_samples=%d", min(len(fixedGraph), len(fixedTemporal)), len(adaptive), h.SegmentSamples)
}

func TestGraphZstdV2SelectsPerSegmentModes(t *testing.T) {
	const segmentSamples = 256
	channels := make([][]int32, 6)
	ids := make([]uint16, len(channels))
	states := make([]uint32, len(channels))
	common := make([]int32, segmentSamples)
	commonState := uint32(97)
	for i := range common {
		commonState = commonState*1664525 + 1013904223
		common[i] = int32(int16(commonState >> 16))
	}
	for ch := range channels {
		ids[ch] = uint16(ch + 1)
		states[ch] = uint32(ch + 11)
		channels[ch] = make([]int32, 3*segmentSamples)
		for i := 0; i < segmentSamples; i++ {
			channels[ch][i] = int32(i*i/16 + ch*3)
			states[ch] = states[ch]*1664525 + 1013904223
			channels[ch][segmentSamples+i] = int32(int16(states[ch] >> 16))
			channels[ch][2*segmentSamples+i] = common[i] + int32(ch)
		}
	}
	parents, coefficients := chooseGraphZstdParents(channels, 16)
	bundle, err := encodeAdaptiveGraphZstdBundleV2(channels, ids, 16, segmentSamples, segmentSamples, parents, coefficients, newGraphZstdTestEncoder(t))
	require.NoError(t, err)
	h, err := ParseGraphZstd(bundle)
	require.NoError(t, err)
	require.Equal(t, uint8(graphZstdVersionV2), h.Version)
	require.Len(t, h.Segments, 3)
	modes := make(map[uint8]struct{})
	for _, segment := range h.Segments {
		modes[segment.mode] = struct{}{}
	}
	assert.Greater(t, len(modes), 1)

	decoded, err := DecodeGraphZstdInt16AllChannels(bundle, 173, 701)
	require.NoError(t, err)
	for ch := range channels {
		expected := make([]int16, 701-173)
		for i, value := range channels[ch][173:701] {
			expected[i] = int16(value)
		}
		assert.Equal(t, expected, decoded[ch])
	}
	t.Logf("v2 modes=%v bytes=%d", h.Segments, len(bundle))
}

func TestGraphZstdEncoderReuseDoesNotLeakDictionary(t *testing.T) {
	encoder := newGraphZstdTestEncoder(t)
	ids := []uint16{1, 2}
	for round := 0; round < 4; round++ {
		channels := make([][]int32, 2)
		for ch := range channels {
			channels[ch] = make([]int32, 1024)
			for i := range channels[ch] {
				channels[ch][i] = int32((i*i*(round+1) + ch*17) & 0xffff)
			}
		}
		parents, coefficients := chooseGraphZstdParents(channels, 16)
		bundle, err := encodeAdaptiveGraphZstdBundleV2(channels, ids, 16, 256, 512, parents, coefficients, encoder)
		require.NoError(t, err)
		decoded, err := DecodeGraphZstdInt16AllChannels(bundle, 0, 1024)
		require.NoError(t, err)
		for ch := range channels {
			expected := make([]int16, 1024)
			for i, value := range channels[ch] {
				expected[i] = int16(value)
			}
			assert.Equal(t, expected, decoded[ch])
		}
	}
}

func TestGraphZstdExceptionSideStream(t *testing.T) {
	const (
		n          = 4096
		sampleRate = 256
	)
	channels := make([][]int16, 8)
	ids := make([]uint16, len(channels))
	for ch := range channels {
		ids[ch] = uint16(ch + 1)
		channels[ch] = make([]int16, n)
		for i := range channels[ch] {
			base := 1200*math.Sin(2*math.Pi*8*float64(i)/sampleRate) + float64((i+ch)%5-2)
			channels[ch][i] = int16(math.Round(base))
		}
		for i := 311 + ch*7; i < n; i += 997 {
			channels[ch][i] = int16(28000 - ch*317)
		}
	}
	bundle, err := EncodeGraphZstdInt16(channels, ids, sampleRate)
	require.NoError(t, err)
	values := make([][]int32, len(channels))
	for ch := range channels {
		values[ch] = make([]int32, n)
		for i, value := range channels[ch] {
			values[ch][i] = int32(value)
		}
	}
	parents, coefficients := chooseGraphZstdParents(values, 16)
	shortValues := make([][]int32, len(values))
	for ch := range values {
		shortValues[ch] = values[ch][:2048]
	}
	raw := encodeGraphZstdSegment(shortValues, parents, coefficients, 16, 0, 2048, true, 0)
	main, side := encodeGraphZstdExceptionRaw(raw, 16)
	require.NotNil(t, main)
	exceptionCompressed := packGraphZstdExceptionPayload(block.CompressZstdRaw(main), side)
	assert.Less(t, len(exceptionCompressed), len(block.CompressZstdRaw(raw)))
	first := graphZstdFirstCandidate{mode: graphZstdModeSpatial | graphZstdModeExceptions, raw: main, exceptions: side, compressed: exceptionCompressed}
	exceptionBundle, err := encodeAdaptiveGraphZstdBundlePacked(shortValues, ids, 16, sampleRate, 2048, parents, coefficients, first, false, graphZstdVersion, newGraphZstdTestEncoder(t))
	require.NoError(t, err)
	exceptionHeader, err := ParseGraphZstd(exceptionBundle)
	require.NoError(t, err)
	require.Len(t, exceptionHeader.Segments, 1)
	assert.NotZero(t, exceptionHeader.Segments[0].mode&graphZstdModeExceptions)
	exceptionDecoded, err := DecodeGraphZstdInt16AllChannels(exceptionBundle, 173, 1901)
	require.NoError(t, err)
	for ch := range channels {
		assert.Equal(t, channels[ch][173:1901], exceptionDecoded[ch])
	}
	v4Bundle, err := encodeAdaptiveGraphZstdBundlePacked(shortValues, ids, 16, sampleRate, 2048, parents, coefficients, first, false, graphZstdVersionV4, newGraphZstdTestEncoder(t))
	require.NoError(t, err)
	v4Decoded, err := DecodeGraphZstdInt16AllChannels(v4Bundle, 173, 1901)
	require.NoError(t, err)
	for ch := range channels {
		assert.Equal(t, channels[ch][173:1901], v4Decoded[ch])
	}
	h, err := ParseGraphZstd(bundle)
	require.NoError(t, err)
	require.Equal(t, uint8(graphZstdVersion), h.Version)
	decoded, err := DecodeGraphZstdInt16AllChannels(bundle, 173, 3501)
	require.NoError(t, err)
	for ch := range channels {
		assert.Equal(t, channels[ch][173:3501], decoded[ch])
	}
}

func TestGraphZstdExceptionBudgetsAdaptToArtifactDensity(t *testing.T) {
	const words = 4096
	raw := make([]byte, 0, words*2)
	state := uint32(17)
	for i := 0; i < words; i++ {
		state = state*1664525 + 1013904223
		value := int16(int(state>>24)%201 - 100)
		if i%41 == 0 {
			value = int16(3000 + i%997)
		}
		raw = binary.LittleEndian.AppendUint16(raw, uint16(value))
	}
	_, singleSide := encodeGraphZstdExceptionRaw(raw, 16)
	assert.Nil(t, singleSide)
	normalSize := len(block.CompressZstdRaw(raw))
	bestSize := normalSize
	bestCount := uint64(0)
	for _, candidate := range encodeGraphZstdExceptionCandidates(raw, 16, 1) {
		payload := packGraphZstdExceptionPayload(block.CompressZstdRaw(candidate.raw), candidate.exceptions)
		if len(payload) < bestSize {
			bestSize = len(payload)
			bestCount, _ = binary.Uvarint(candidate.exceptions[1:])
		}
	}
	assert.Less(t, bestSize, normalSize)
	assert.Greater(t, bestCount, uint64(words/64))
	t.Logf("normal=%d adaptive=%d exceptions=%d", normalSize, bestSize, bestCount)
}

func TestGraphZstdPerChannelBitWidths(t *testing.T) {
	const (
		channelCount = 4
		samples      = 1024
	)
	channels := make([][]int32, channelCount)
	raw := make([]byte, 0, channelCount*samples*2)
	for ch := range channels {
		state := uint32(101 + ch*37)
		channels[ch] = make([]int32, samples)
		for i := 0; i < samples; i++ {
			state = state*1664525 + 1013904223
			var value int32
			switch ch {
			case 0:
				value = int32(state%7) - 3
			case 1:
				value = int32(state%201) - 100
			case 2:
				value = int32(state%4001) - 2000
			default:
				value = int32(state%101) - 50
				if i%127 == 0 {
					value = 12000 + int32(i)
				}
			}
			channels[ch][i] = value
			raw = binary.LittleEndian.AppendUint16(raw, uint16(value))
		}
	}
	globalBest, perChannelBest := int(^uint(0)>>1), int(^uint(0)>>1)
	var bestPerChannel graphZstdFirstCandidate
	for _, candidate := range encodeGraphZstdExceptionCandidates(raw, 16, channelCount) {
		payloadSize := len(packGraphZstdExceptionPayload(block.CompressZstdRaw(candidate.raw), candidate.exceptions))
		if candidate.exceptions[0] == 0x80 {
			if payloadSize < perChannelBest {
				perChannelBest, bestPerChannel = payloadSize, candidate
			}
		} else if payloadSize < globalBest {
			globalBest = payloadSize
		}
	}
	require.NotNil(t, bestPerChannel.raw)
	assert.Less(t, perChannelBest, globalBest)
	bestPerChannel.mode = graphZstdModeExceptions
	bestPerChannel.compressed = packGraphZstdExceptionPayload(block.CompressZstdRaw(bestPerChannel.raw), bestPerChannel.exceptions)
	parents := []int16{grrbNoParent, grrbNoParent, grrbNoParent, grrbNoParent}
	bundle, err := encodeAdaptiveGraphZstdBundlePacked(channels, []uint16{1, 2, 3, 4}, 16, samples, samples, parents, make([]int32, channelCount), bestPerChannel, false, graphZstdVersion, newGraphZstdTestEncoder(t))
	require.NoError(t, err)
	decoded, err := DecodeGraphZstdInt16AllChannels(bundle, 0, samples)
	require.NoError(t, err)
	for ch := range channels {
		expected := make([]int16, samples)
		for i, value := range channels[ch] {
			expected[i] = int16(value)
		}
		assert.Equal(t, expected, decoded[ch])
	}
	t.Logf("global=%d per_channel=%d", globalBest, perChannelBest)
}

func TestGraphZstdV3BackwardCompatibility(t *testing.T) {
	channels := [][]int32{
		make([]int32, 1024),
		make([]int32, 1024),
	}
	for i := range channels[0] {
		channels[0][i] = int32(i*i - 300*i)
		channels[1][i] = channels[0][i] + int32(i%7)
	}
	parents, coefficients := chooseGraphZstdParents(channels, 16)
	firstRaw := encodeGraphZstdSegment(channels, parents, coefficients, 16, 0, 512, true, 2)
	first := graphZstdFirstCandidate{mode: graphZstdModeSpatial | 2, raw: firstRaw, compressed: block.CompressZstdRaw(firstRaw)}
	bundle, err := encodeAdaptiveGraphZstdBundlePacked(channels, []uint16{1, 2}, 16, 256, 512, parents, coefficients, first, false, graphZstdVersionV3, newGraphZstdTestEncoder(t))
	require.NoError(t, err)
	h, err := ParseGraphZstd(bundle)
	require.NoError(t, err)
	assert.Equal(t, uint8(graphZstdVersionV3), h.Version)
	decoded, err := DecodeGraphZstdInt16AllChannels(bundle, 19, 811)
	require.NoError(t, err)
	for ch := range channels {
		expected := make([]int16, 811-19)
		for i, value := range channels[ch][19:811] {
			expected[i] = int16(value)
		}
		assert.Equal(t, expected, decoded[ch])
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
	all, err := DecodeGraphZstdInt24AllChannels(bundle, 1, len(channels[0])-1)
	require.NoError(t, err)
	for ch := range channels {
		got, err := DecodeGraphZstdInt24Channel(bundle, ch, 0, len(channels[ch]))
		require.NoError(t, err)
		assert.Equal(t, channels[ch], got)
		assert.Equal(t, channels[ch][1:len(channels[ch])-1], all[ch])
	}
	parents, coefficients := chooseGraphZstdParents(channels, 24)
	v2Bundle, err := encodeAdaptiveGraphZstdBundleV2(channels, []uint16{1, 2, 3}, 24, 2, len(channels[0]), parents, coefficients, newGraphZstdTestEncoder(t))
	require.NoError(t, err)
	v2All, err := DecodeGraphZstdInt24AllChannels(v2Bundle, 0, len(channels[0]))
	require.NoError(t, err)
	assert.Equal(t, channels, v2All)

	raw := make([]byte, 0, 256*3)
	for i := 0; i < 256; i++ {
		value := int32(i%9 - 4)
		if i == 71 || i == 199 {
			value = 8_000_000 - int32(i)
		}
		raw = append(raw, byte(value), byte(value>>8), byte(value>>16))
	}
	main, exceptions := encodeGraphZstdExceptionRaw(raw, 24)
	require.NotNil(t, main)
	restored, err := restoreGraphZstdExceptions(main, exceptions, len(raw), 24)
	require.NoError(t, err)
	assert.Equal(t, raw, restored)
	_, err = restoreGraphZstdExceptions(main, exceptions[:len(exceptions)-1], len(raw), 24)
	assert.Error(t, err)
}

func TestGraphZstdRejectsCorruption(t *testing.T) {
	channels := [][]int16{{1, 2, 3, 4}, {2, 3, 4, 5}}
	bundle, err := EncodeGraphZstdInt16(channels, []uint16{1, 2}, 2)
	require.NoError(t, err)
	bundle[len(bundle)/2] ^= 0x80
	_, err = ParseGraphZstd(bundle)
	assert.Error(t, err)
}
