package strategy

import (
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestAdaptiveSelectorReusesStableWinnerAndDetectsDrift(t *testing.T) {
	selector := NewAdaptiveSelector()
	stable := make([]int16, 2048)
	for i := range stable {
		stable[i] = int16(i / 8)
	}
	_, reuse := selector.PreferredInt16(3, stable)
	require.False(t, reuse)
	selector.ObserveInt16(3, stable, wire.AlgoWavPack, false)
	algo, reuse := selector.PreferredInt16(3, stable)
	require.True(t, reuse)
	require.Equal(t, wire.AlgoWavPack, algo)

	drifted := make([]int16, len(stable))
	for i := range drifted {
		drifted[i] = int16((i*7919)%65535 - 32768)
	}
	_, reuse = selector.PreferredInt16(3, drifted)
	require.False(t, reuse)
}

func TestBundleProfileDetectsCrossChannelSimilarity(t *testing.T) {
	base, close, far := make([]int16, 4096), make([]int16, 4096), make([]int16, 4096)
	for i := range base {
		base[i] = int16(i/4 + (i%11)*2)
		close[i] = base[i] + int16(i%3)
		far[i] = int16((i*3571)%65535 - 32768)
	}
	require.Less(t, profileBundle([][]int16{base, close}).crossPermille, profileBundle([][]int16{base, far}).crossPermille)
}
