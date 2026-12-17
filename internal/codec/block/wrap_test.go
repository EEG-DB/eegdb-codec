package block

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"github.com/pierrec/lz4/v4"
	"math/rand"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestWrappedPayloadCarriesInnerAlgorithm(t *testing.T) {
	inner := bytes.Repeat([]byte{1, 2, 3, 4}, 4096)
	for _, test := range []struct {
		name  string
		codec BlockCodec
		outer wire.Algo
	}{{"lz4", BlockCodecLZ4, wire.AlgoLZ4}, {"zstd", BlockCodecZstd, wire.AlgoZstd}} {
		t.Run(test.name, func(t *testing.T) {
			payload, outer, err := Wrap(inner, wire.AlgoGorillaXOR, test.codec)
			require.NoError(t, err)
			require.Equal(t, test.outer, outer)
			require.Equal(t, byte(wire.AlgoGorillaXOR), payload[0])

			decoded, innerAlgo, err := Unwrap(payload, outer, len(inner))
			require.NoError(t, err)
			require.Equal(t, wire.AlgoGorillaXOR, innerAlgo)
			require.Equal(t, inner, decoded)
		})
	}
}

func TestBestLargePayloadRoundTrip(t *testing.T) {
	inner := make([]byte, adaptiveExactLimit*4)
	for index := range inner {
		inner[index] = byte(index%17 + index/4096%5)
	}
	payload, outer, err := Wrap(inner, wire.AlgoDeltaBitPack, BlockCodecSmallest)
	require.NoError(t, err)
	require.Contains(t, []wire.Algo{wire.AlgoLZ4, wire.AlgoZstd}, outer)

	decoded, innerAlgo, err := Unwrap(payload, outer, len(inner))
	require.NoError(t, err)
	require.Equal(t, wire.AlgoDeltaBitPack, innerAlgo)
	require.Equal(t, inner, decoded)
}

func TestLZ4IncompressiblePayloadFallsBack(t *testing.T) {
	inner := make([]byte, 8192)
	_, err := rand.New(rand.NewSource(42)).Read(inner)
	require.NoError(t, err)

	payload, outer, err := Wrap(inner, wire.AlgoDeltaBitPack, BlockCodecLZ4)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoDeltaBitPack, outer)
	require.Equal(t, inner, payload)
}

func TestBestBlockProbeSamplesWholePayload(t *testing.T) {
	inner := make([]byte, adaptiveExactLimit*2)
	for index := range inner {
		inner[index] = byte(index / adaptiveProbeSize)
	}
	probe := adaptiveBlockProbe(inner)
	require.Len(t, probe, adaptiveProbeSize)
	require.Equal(t, inner[:adaptiveProbeSize/3], probe[:adaptiveProbeSize/3])
	require.Equal(t, inner[len(inner)-(adaptiveProbeSize-adaptiveProbeSize/3*2):], probe[adaptiveProbeSize/3*2:])
}

func TestWrappedPayloadRejectsNestedWrapperAlgorithm(t *testing.T) {
	inner := bytes.Repeat([]byte{9}, 4096)
	payload, outer, err := Wrap(inner, wire.AlgoDeltaBitPack, BlockCodecZstd)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoZstd, outer)
	payload[0] = byte(wire.AlgoLZ4)
	_, _, err = Unwrap(payload, outer, len(inner))
	require.ErrorContains(t, err, "invalid inner algorithm")
}

func TestPooledCompressionMatchesReferenceAndOwnsOutput(t *testing.T) {
	rng := rand.New(rand.NewSource(16))
	noise := make([]byte, 8192)
	_, err := rng.Read(noise)
	require.NoError(t, err)
	for _, inner := range [][]byte{nil, {1, 2, 3}, bytes.Repeat([]byte{1, 2, 3, 4}, 2048), noise, bytes.Repeat([]byte{7}, maxPooledCompressionSize+1)} {
		header := make([]byte, HeaderSize)
		header[0] = byte(wire.AlgoDeltaBitPack)
		binary.LittleEndian.PutUint32(header[1:], uint32(len(inner)))
		wantZstd := append(append([]byte(nil), header...), CompressZstdRaw(inner)...)
		buf := make([]byte, lz4.CompressBlockBound(len(inner)))
		n, err := lz4.CompressBlock(inner, buf, nil)
		require.NoError(t, err)
		wantLZ4 := append(append([]byte(nil), header...), buf[:n]...)
		for _, mode := range []BlockCodec{BlockCodecLZ4, BlockCodecZstd, BlockCodecSmallest} {
			want, algo := inner, wire.AlgoDeltaBitPack
			if mode != BlockCodecZstd && n > 0 && len(wantLZ4) < len(want) {
				want, algo = wantLZ4, wire.AlgoLZ4
			}
			if mode != BlockCodecLZ4 && len(wantZstd) < len(want) {
				want, algo = wantZstd, wire.AlgoZstd
			}
			got, actual, err := Wrap(inner, wire.AlgoDeltaBitPack, mode)
			require.NoError(t, err)
			// Above the probe threshold the estimated winner may differ.
			if mode == BlockCodecSmallest && len(inner) > adaptiveExactLimit {
				switch actual {
				case wire.AlgoLZ4:
					want, algo = wantLZ4, wire.AlgoLZ4
				case wire.AlgoZstd:
					want, algo = wantZstd, wire.AlgoZstd
				}
			}
			require.Equal(t, algo, actual)
			_, _, err = Wrap(noise, wire.AlgoGorillaXOR, mode)
			require.NoError(t, err)
			require.Equal(t, want, got)
			if actual != wire.AlgoDeltaBitPack {
				require.LessOrEqual(t, cap(got), 2*len(got))
			}
		}
	}
}

func TestPooledCompressionConcurrent(t *testing.T) {
	for worker := 0; worker < 8; worker++ {
		t.Run(fmt.Sprintf("worker-%d", worker), func(t *testing.T) {
			t.Parallel()
			for _, codec := range []BlockCodec{BlockCodecLZ4, BlockCodecZstd} {
				inner := bytes.Repeat([]byte{byte(worker), 1, 2, 3}, 1024+worker)
				for i := 0; i < 10; i++ {
					payload, algo, err := Wrap(inner, wire.AlgoDeltaBitPack, codec)
					require.NoError(t, err)
					decoded, innerAlgo, err := Unwrap(payload, algo, len(inner))
					require.NoError(t, err)
					require.Equal(t, wire.AlgoDeltaBitPack, innerAlgo)
					require.Equal(t, inner, decoded)
				}
			}
		})
	}
}
