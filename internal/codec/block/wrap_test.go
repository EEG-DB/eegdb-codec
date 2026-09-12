package block

import (
	"bytes"
	"math/rand"
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/wire"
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
