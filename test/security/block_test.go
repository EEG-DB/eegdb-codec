package security_test

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestBlockUnwrapRejectsDeclaredLengthBeforeAllocation(t *testing.T) {
	for _, algo := range []wire.Algo{wire.AlgoLZ4, wire.AlgoZstd} {
		t.Run(codec.BlockCodec(algo-wire.AlgoLZ4).String(), func(t *testing.T) {
			payload := make([]byte, block.HeaderSize)
			payload[0] = byte(wire.AlgoDeltaBitPack)
			binary.LittleEndian.PutUint32(payload[1:], uint32(block.MaxInnerSize))

			_, _, err := block.Unwrap(payload, algo, 1024)
			require.Error(t, err)
			require.True(t, strings.Contains(err.Error(), "exceeds limit"), err.Error())
		})
	}
}

func TestTypedDecodeUsesSampleBasedBlockLimit(t *testing.T) {
	payload := make([]byte, block.HeaderSize)
	payload[0] = byte(wire.AlgoDeltaBitPack)
	binary.LittleEndian.PutUint32(payload[1:], 2<<20)

	_, err := codec.DecodeInt16Samples(payload, wire.AlgoLZ4, 10)
	require.ErrorContains(t, err, "exceeds limit")
}
