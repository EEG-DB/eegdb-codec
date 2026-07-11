package compress

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBlockUnwrapRejectsDeclaredLengthBeforeAllocation(t *testing.T) {
	for _, algo := range []uint8{commonCompressLZ4, commonCompressZstd} {
		t.Run(BlockCodec(algo-commonCompressLZ4).String(), func(t *testing.T) {
			wire := make([]byte, blockInnerLenSize)
			binary.LittleEndian.PutUint32(wire, uint32(maxBlockInnerSize))

			_, err := unwrapBlock(wire, algo, 1024)
			require.Error(t, err)
			require.True(t, strings.Contains(err.Error(), "exceeds limit"), err.Error())
		})
	}
}

func TestTypedDecodeUsesSampleBasedBlockLimit(t *testing.T) {
	wire := make([]byte, blockInnerLenSize)
	binary.LittleEndian.PutUint32(wire, 2<<20)

	_, err := DecodeInt16Samples(wire, commonCompressLZ4, 10)
	require.ErrorContains(t, err, "exceeds limit")
}
