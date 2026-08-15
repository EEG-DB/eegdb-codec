package block

import (
	"bytes"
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

func TestWrappedPayloadRejectsNestedWrapperAlgorithm(t *testing.T) {
	inner := bytes.Repeat([]byte{9}, 4096)
	payload, outer, err := Wrap(inner, wire.AlgoDeltaBitPack, BlockCodecZstd)
	require.NoError(t, err)
	require.Equal(t, wire.AlgoZstd, outer)
	payload[0] = byte(wire.AlgoLZ4)
	_, _, err = Unwrap(payload, outer, len(inner))
	require.ErrorContains(t, err, "invalid inner algorithm")
}
