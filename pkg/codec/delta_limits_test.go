package codec

import (
	"github.com/stretchr/testify/require"
	"slices"
	"testing"
)

func TestTwoSampleDeltaSegmentsRoundTrip(t *testing.T) {
	for _, n := range []int{1<<20 - 2, 1 << 20, 1<<20 + 1, 1100000} {
		v := make([]int16, n)
		for i := range v {
			v[i] = int16(i%2*65535 - 32768)
		}
		for _, mode := range []BlockCodec{BlockCodecLZ4, BlockCodecZstd} {
			payload, algo, err := EncodeInt16SamplesWithCodec(v, mode, 2, 1)
			require.NoError(t, err)
			full, err := DecodeInt16Samples(payload, algo, n)
			require.NoError(t, err)
			require.True(t, slices.Equal(full, v))
			tail, err := DecodeInt16SamplesRange(payload, algo, n, n-32, n)
			require.NoError(t, err)
			require.Equal(t, v[n-32:], tail)
		}
	}
}
