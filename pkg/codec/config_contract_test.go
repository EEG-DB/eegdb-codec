package codec

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBlockCodecStablePublicIDs(t *testing.T) {
	// These IDs are part of the public codec API used by C/Python callers and
	// transport adapters. Append new codecs; do not reorder existing values.
	assert.Equal(t, 0, int(BlockCodecLZ4))
	assert.Equal(t, 1, int(BlockCodecZstd))
	assert.Equal(t, 2, int(BlockCodecFLAC))
	assert.Equal(t, 3, int(BlockCodecWavPack))
	assert.Equal(t, 4, int(BlockCodecBest))
	for value := BlockCodecLZ4; value <= BlockCodecBest; value++ {
		assert.True(t, ValidBlockCodec(value))
	}
}
