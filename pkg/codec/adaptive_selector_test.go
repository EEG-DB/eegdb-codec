package codec

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestAdaptiveModesParse(t *testing.T) {
	for _, name := range []string{"fast", "balanced", "smallest"} {
		mode, err := ParseBlockCodec(name)
		require.NoError(t, err)
		require.True(t, IsAdaptiveBlockCodec(mode))
	}
	_, err := ParseBlockCodec("best")
	require.Error(t, err)
}

func TestAdaptiveModesRoundTrip(t *testing.T) {
	values := benchmarkEEGInt16()
	for _, mode := range []BlockCodec{BlockCodecFast, BlockCodecBalanced, BlockCodecSmallest} {
		t.Run(mode.String(), func(t *testing.T) {
			selector := NewAdaptiveSelector(wire.DefaultSegmentDurationSec, mode)
			encoded, err := selector.EncodeInt16(1, values, 512)
			require.NoError(t, err)
			decoded, err := DecodeInt16Samples(encoded.Payload, encoded.Algo, len(values))
			require.NoError(t, err)
			require.Equal(t, values, decoded)
		})
	}
}
