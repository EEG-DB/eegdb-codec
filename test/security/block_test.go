package security_test

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/compress"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestBlockUnwrapRejectsDeclaredLengthBeforeAllocation(t *testing.T) {
	for _, algo := range []wire.Algo{wire.AlgoLZ4, wire.AlgoZstd} {
		t.Run(codec.BlockCodec(algo-wire.AlgoLZ4).String(), func(t *testing.T) {
			payload := make([]byte, block.InnerLenSize)
			binary.LittleEndian.PutUint32(payload, uint32(block.MaxInnerSize))

			_, err := block.Unwrap(payload, algo, 1024)
			require.Error(t, err)
			require.True(t, strings.Contains(err.Error(), "exceeds limit"), err.Error())
		})
	}
}

func TestTypedDecodeUsesSampleBasedBlockLimit(t *testing.T) {
	payload := make([]byte, block.InnerLenSize)
	binary.LittleEndian.PutUint32(payload, 2<<20)

	_, err := compress.DecodeInt16Samples(payload, uint8(wire.AlgoLZ4), 10)
	require.ErrorContains(t, err, "exceeds limit")
}
