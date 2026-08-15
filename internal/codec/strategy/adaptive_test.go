package strategy

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdaptiveSelectorReusesStableWinnerAndDetectsDrift(t *testing.T) {
	selector := NewAdaptiveSelector()
	stable := make([]int16, 2048)
	for i := range stable {
		stable[i] = int16(i / 8)
	}
	first, err := selector.EncodeInt16(3, stable, 1000)
	require.NoError(t, err)
	require.False(t, first.Reused)
	second, err := selector.EncodeInt16(3, stable, 1000)
	require.NoError(t, err)
	require.True(t, second.Reused)
	require.Equal(t, first.Algo, second.Algo)

	drifted := make([]int16, len(stable))
	for i := range drifted {
		drifted[i] = int16((i*7919)%65535 - 32768)
	}
	driftedResult, err := selector.EncodeInt16(3, drifted, 1000)
	require.NoError(t, err)
	require.False(t, driftedResult.Reused)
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
