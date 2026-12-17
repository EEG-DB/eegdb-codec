package codec

import (
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"math"
	"math/rand"
	"testing"
)

func synthInt16(n int) []int16 {
	out := make([]int16, n)
	for i := range out {
		tm := float64(i) / float64(n)
		physical := 100.0 * math.Sin(2*math.Pi*10.0*tm)
		d := (physical+500)/1000.0*65535 - 32768
		out[i] = int16(math.Round(d))
	}
	return out
}

func TestFLACInt16RoundTrip(t *testing.T) {
	samples := synthInt16(2500)
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecFLAC, 250, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	assert.Equal(t, wire.AlgoFLAC, algo)
	assert.Less(t, len(payload), len(samples)*2, "prediction analysis should beat raw PCM")

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestWavPackInt16RoundTrip(t *testing.T) {
	samples := synthInt16(2500)
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecWavPack, 250, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	assert.Equal(t, wire.AlgoWavPack, algo)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestFLACPartialRangeMatchesFull(t *testing.T) {
	samples := synthInt16(2500)
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecFLAC, 250, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)

	full, err := DecodeInt16SamplesRange(payload, algo, len(samples), 0, len(samples))
	require.NoError(t, err)
	partial, err := DecodeInt16SamplesRange(payload, algo, len(samples), 600, 1200)
	require.NoError(t, err)
	assert.Equal(t, full[600:1200], partial)
}

func TestWavPackPartialRangeMatchesFull(t *testing.T) {
	samples := synthInt16(2500)
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecWavPack, 250, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)

	full, err := DecodeInt16SamplesRange(payload, algo, len(samples), 0, len(samples))
	require.NoError(t, err)
	partial, err := DecodeInt16SamplesRange(payload, algo, len(samples), 800, 1600)
	require.NoError(t, err)
	assert.Equal(t, full[800:1600], partial)
}

func TestBestMaySelectFLACOrWavPack(t *testing.T) {
	samples := synthInt16(1024)
	for i := range samples {
		samples[i] = int16(1000 + i%3)
	}
	payload, algo, err := EncodeInt16SamplesWithCodec(samples, BlockCodecSmallest, 256, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	assert.Contains(t, []wire.Algo{
		wire.AlgoDeltaBitPack,
		wire.AlgoLZ4,
		wire.AlgoZstd,
		wire.AlgoFLAC,
		wire.AlgoWavPack,
		wire.AlgoLPCRice,
	}, algo)
	assert.Less(t, len(payload), len(samples)*2)

	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestFLACInt24RoundTrip(t *testing.T) {
	samples := make([]int32, 512)
	for i := range samples {
		samples[i] = int32(10000 + (i%5)*100)
	}
	payload, algo, err := EncodeInt32SamplesWithCodec(samples, BlockCodecFLAC, 256, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	assert.Equal(t, wire.AlgoFLAC, algo)

	got, err := DecodeInt32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestWavPackInt24RoundTrip(t *testing.T) {
	samples := make([]int32, 512)
	for i := range samples {
		samples[i] = int32(10000 + (i%5)*100)
	}
	payload, algo, err := EncodeInt32SamplesWithCodec(samples, BlockCodecWavPack, 256, wire.DefaultSegmentDurationSec)
	require.NoError(t, err)
	assert.Equal(t, wire.AlgoWavPack, algo)

	got, err := DecodeInt32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)
}

func TestWavPackInt24SignedTransientRoundTrip(t *testing.T) {
	samples := make([]int32, 8192)
	for i := range samples {
		samples[i] = int32(i%257-128) * 32767
		if i%997 == 0 {
			samples[i] = 8388607
		}
		if i%991 == 0 {
			samples[i] = -8388608
		}
	}
	payload, algo, err := EncodeInt32SamplesWithCodec(samples, BlockCodecWavPack, 512, 1)
	require.NoError(t, err)
	got, err := DecodeInt32Samples(payload, algo, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, got)
	for _, start := range []int{0, 4090, 7680} {
		got, err := DecodeInt32SamplesRange(payload, algo, len(samples), start, start+512)
		require.NoError(t, err)
		require.Equal(t, samples[start:start+512], got)
	}
}

func TestWavPackCorruptBlock(t *testing.T) {
	samples := make([]int16, 256)
	rng := rand.New(rand.NewSource(1))
	for i := range samples {
		samples[i] = int16(rng.Intn(500))
	}
	payload, algo, err := EncodeInt16SamplesPreferred(samples, wire.AlgoWavPack, 256, 1)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoWavPack, algo)
	payload[len(payload)/2] ^= 1
	got, err := DecodeInt16Samples(payload, algo, len(samples))
	require.Error(t, err)
	require.Nil(t, got)
	got, err = DecodeInt16SamplesRange(payload, algo, len(samples), 0, 1)
	require.Error(t, err)
	require.Nil(t, got)
	_, code, err := DecodeRaw(wire.DataTypeADC_RAW_INT16, algo, len(samples), payload)
	require.Error(t, err)
	require.NotZero(t, code)
}

func TestRejectInt24DecodedAsInt16(t *testing.T) {
	src := [][]int32{{70000, 70001}, {-70000, -70001}}
	payload, algo, err := EncodeInt32SamplesPreferred(src[0], wire.AlgoFLAC, 256, 1)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoFLAC, algo)
	for _, end := range []int{1, 2} {
		got, err := DecodeInt16SamplesRange(payload, algo, 2, 0, end)
		require.Error(t, err)
		require.Nil(t, got)
	}
	for _, tc := range []struct {
		name    string
		encode  func([][]int32, []uint16, float64) ([]byte, error)
		decode  func([]byte, int, int, int) ([]int16, error)
		correct func([]byte, int, int, int) ([]int32, error)
	}{
		{"GraphRice", EncodeGraphRiceInt24, DecodeGraphRiceInt16Channel, DecodeGraphRiceInt24Channel},
		{"MCRice", EncodeMCRiceInt24, DecodeMCRiceInt16Channel, DecodeMCRiceInt24Channel},
		{"MCFB", EncodeMCFBInt24, DecodeMCFBInt16Channel, DecodeMCFBInt24Channel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle, err := tc.encode(src, []uint16{0, 1}, 256)
			require.NoError(t, err)
			for i := range src {
				got, err := tc.decode(bundle, i, 0, 2)
				require.Error(t, err)
				require.Nil(t, got)
				row, err := tc.correct(bundle, i, 0, 2)
				require.NoError(t, err)
				require.Equal(t, src[i], row)
			}
		})
	}
}
