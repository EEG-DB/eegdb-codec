package codec

import (
	"math/rand"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestSharedHuffmanPublicRoundTripAndCABI(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	values := make([]int16, 16000)
	for i := range values {
		// Keep the increment alphabet small while the levels span many ranks.
		if i > 0 {
			values[i] = values[i-1] + int16((r.Intn(32)*2-31)*17)
		}
	}
	options := SharedHuffmanOptions{FrameSamples: 160, SampleRate: 160, SegmentDurationSec: 1, BlockCodec: BlockCodecSmallest}
	payload, algo, err := EncodeInt16SharedHuffman(values, options)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoSharedHuffman, algo)
	baseline, _, err := EncodeInt16SamplesWithCodec(values, BlockCodecSmallest, 160, 1)
	require.NoError(t, err)
	require.Less(t, len(payload), len(baseline))
	got, err := DecodeInt16SamplesRange(payload, algo, len(values), 159, 481)
	require.NoError(t, err)
	require.Equal(t, values[159:481], got)
	bytes, status, err := DecodeRaw(wire.DataTypeADC_RAW_INT16, algo, len(values), payload)
	require.NoError(t, err)
	require.Equal(t, CABI_OK, status)
	require.Len(t, bytes, len(values)*2)
	reader, err := NewSharedHuffmanReader(payload, wire.DataTypeADC_RAW_INT16, len(values))
	require.NoError(t, err)
	payload[0] = 0 // reader owns its backing memory
	decoded, err := reader.ReadRange(159, 481)
	require.NoError(t, err)
	for i, v := range decoded {
		require.Equal(t, int32(values[159+i]), v)
	}
	for i := 0; i < 4; i++ {
		t.Run("concurrent", func(t *testing.T) { t.Parallel(); _, err := reader.ReadRange(500, 700); require.NoError(t, err) })
	}
}

func TestSharedHuffmanPublicFallbackAndINT24(t *testing.T) {
	values := make([]int32, 8193)
	r := rand.New(rand.NewSource(2))
	for i := range values {
		values[i] = int32(r.Intn(1<<24) - (1 << 23))
	}
	options := SharedHuffmanOptions{FrameSamples: 256, SampleRate: 256, SegmentDurationSec: 1, BlockCodec: BlockCodecBalanced}
	payload, algo, err := EncodeInt24SharedHuffman(values, options)
	require.NoError(t, err)
	baseline, _, err := EncodeInt32SamplesWithCodec(values, options.BlockCodec, 256, 1)
	require.NoError(t, err)
	require.LessOrEqual(t, len(payload), len(baseline))
	got, err := DecodeInt32SamplesRange(payload, algo, len(values), 255, 513)
	require.NoError(t, err)
	require.Equal(t, values[255:513], got)
	short := []int16{1, 2, 3}
	p, a, err := EncodeInt16SharedHuffman(short, options)
	require.NoError(t, err)
	want, wa, err := EncodeInt16SamplesWithCodec(short, options.BlockCodec, 256, 1)
	require.NoError(t, err)
	require.Equal(t, wa, a)
	require.Equal(t, want, p)
	options.FrameSamples = 0
	_, _, err = EncodeInt24SharedHuffman(values, options)
	require.Error(t, err)
	options.FrameSamples = 256
	options.BlockCodec = BlockCodec(-1)
	_, _, err = EncodeInt24SharedHuffman(values, options)
	require.Error(t, err)
}

func TestSharedHuffmanKeepsSmallerRankedData(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	x := make([]int16, 16000)
	for i := range x {
		x[i] = int16((r.Intn(32) - 16) * 397)
	}
	options := SharedHuffmanOptions{FrameSamples: 160, SampleRate: 160, SegmentDurationSec: 1, BlockCodec: BlockCodecSmallest}
	payload, algo, err := EncodeInt16SharedHuffman(x, options)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoColumnar, algo)
	require.Equal(t, []byte{1, 4}, payload[:2])
	got, err := DecodeInt16SamplesRange(payload, algo, len(x), 113, 8199)
	require.NoError(t, err)
	require.Equal(t, x[113:8199], got)
}
