package codec

import (
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/lossy"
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

func TestBlockCodecMappingsDoNotDependOnEnumOrdinals(t *testing.T) {
	tests := []struct {
		public   BlockCodec
		internal block.BlockCodec
	}{
		{BlockCodecLZ4, block.BlockCodecLZ4},
		{BlockCodecZstd, block.BlockCodecZstd},
		{BlockCodecFLAC, block.BlockCodecFLAC},
		{BlockCodecWavPack, block.BlockCodecWavPack},
		{BlockCodecBest, block.BlockCodecBest},
	}
	for _, test := range tests {
		assert.Equal(t, test.internal, internalBlockCodec(test.public))
		assert.Equal(t, test.public, publicBlockCodec(test.internal))
	}
	assert.False(t, block.ValidBlockCodec(internalBlockCodec(BlockCodec(99))))
}

func TestLossyCodecMappingsDoNotDependOnEnumOrdinals(t *testing.T) {
	tests := []struct {
		internal lossy.LossyCodec
		public   LossyCodec
	}{
		{lossy.LossyCodecNone, LossyCodecNone},
		{lossy.LossyCodecDWT, LossyCodecDWT},
		{lossy.LossyCodecDCT, LossyCodecDCT},
		{lossy.LossyCodecUV, LossyCodecUV},
	}
	for _, test := range tests {
		assert.Equal(t, test.public, publicLossyCodec(test.internal))
	}
}
