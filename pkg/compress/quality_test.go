package compress

import (
	"github.com/stretchr/testify/assert"
	"math"
	"testing"
)

func TestEEGQuality(t *testing.T) {
	original := make([]float64, 256)
	for i := range original {
		original[i] = 20 * math.Sin(2*math.Pi*10*float64(i)/256)
	}
	perfect := EEGQuality(original, append([]float64(nil), original...), 256)
	assert.Zero(t, perfect.RMSE)
	assert.Equal(t, 1.0, perfect.Correlation)
	assert.Zero(t, perfect.BandPowerPRD["alpha"])

	rebuilt := append([]float64(nil), original...)
	for i := range rebuilt {
		rebuilt[i] += 0.1
	}
	q := EEGQuality(original, rebuilt, 256)
	assert.InDelta(t, .1, q.RMSE, 1e-9)
	assert.InDelta(t, .1, q.MaxAbsError, 1e-9)
}
