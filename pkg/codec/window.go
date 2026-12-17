package codec

import (
	"math"

	"github.com/EEG-DB/eegdb-codec/internal/codec/strategy"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// SignalTile describes one short interval on the caller's time axis.
type SignalTile struct {
	EstimatedBytes         int
	samples                int
	first, last, roughness float64
}

// MeasureSignalTile estimates a delta code width for integers and uses raw
// byte cost for floats. Absolute differences preserve the channel's own units.
func MeasureSignalTile[T int16 | int32 | int64 | float32 | float64](x []T) SignalTile {
	if len(x) == 0 {
		return SignalTile{}
	}
	t := SignalTile{samples: len(x), first: float64(x[0]), last: float64(x[len(x)-1])}
	for i := 1; i < len(x); i++ {
		t.roughness += math.Abs(float64(x[i]) - float64(x[i-1]))
	}
	t.roughness /= float64(max(1, len(x)-1))
	switch any(x).(type) {
	case []float32:
		t.EstimatedBytes = 4 * len(x)
	case []float64:
		t.EstimatedBytes = 8 * len(x)
	default:
		bits := 1 + math.Ceil(math.Log2(1+2*t.roughness))
		t.EstimatedBytes = (len(x)*int(bits) + 7) / 8
	}
	return t
}

// WindowEvidence accumulates independent channels covering the same interval.
type WindowEvidence struct {
	EstimatedBytes  int
	active, changes int
}

// Add reports a local boundary. Ignore undersampled pairs when voting.
// A sustained change in delta scale or a large jump between tiles can
// justify resetting the predictor even for two flat plateaus.
func (e *WindowEvidence) Add(prev, cur SignalTile) bool {
	e.EstimatedBytes += cur.EstimatedBytes
	if min(prev.samples, cur.samples) < 8 {
		return false
	}
	e.active++
	lo, hi := min(prev.roughness, cur.roughness), max(prev.roughness, cur.roughness)
	if hi > 5*lo || math.Abs(cur.first-prev.last) > 16*hi {
		e.changes++
		return true
	}
	return false
}

// RecommendBoundary considers the cost already accumulated before this
// interval. A local change needs support from a third of voting channels.
func (e WindowEvidence) RecommendBoundary(accumulated, target int) bool {
	return (target > 0 && accumulated >= target) || (e.active > 0 && 3*e.changes >= e.active)
}

// EstimateBalancedPCM estimates the minimum single-channel payload and its
// algorithm family before the balanced speed tradeoff. int32 represents signed
// INT24. The estimate excludes storage headers, bundles and stream history.
// Empty input returns AlgoNone and zero bytes.
func EstimateBalancedPCM[T int16 | int32](samples []T, sampleRate, segmentDurationSec float64) (wire.Algo, int) {
	return strategy.EstimateBalancedPCM(samples, sampleRate, segmentDurationSec)
}

// ReferenceGain estimates bits per sample saved by fitting a reference to
// first differences. It is a change detector, not a payload size or a
// commitment to a particular parent. Sample at most 32 adjacent pairs.
func ReferenceGain[T int16 | int32](x, ref []T) float64 {
	if len(x) != len(ref) || len(x) < 17 {
		return 0
	}
	var xx, yy, xy float64
	n := min(32, len(x)-1)
	for i := 0; i < n; i++ {
		j := 1 + i*(len(x)-2)/(n-1)
		a := float64(x[j]) - float64(x[j-1])
		b := float64(ref[j]) - float64(ref[j-1])
		xx += a * a
		yy += b * b
		xy += a * b
	}
	if xx == 0 || yy == 0 {
		return 0
	}
	// Residual power after fitting a slope, with a floor of one ADC
	// count squared per transition for nearly identical channels.
	residual := max(float64(n), xx-xy*xy/yy)
	if residual >= xx {
		return 0
	}
	return .5 * math.Log2(xx/residual)
}
