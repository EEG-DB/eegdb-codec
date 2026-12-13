package codec

import "testing"

func TestWindowEvidence(t *testing.T) {
	flat := MeasureSignalTile(make([]int16, 16))
	step := MeasureSignalTile([]int16{17, 17, 17, 17, 17, 17, 17, 17})
	rough := MeasureSignalTile([]float64{0, 1e-14, 0, -1e-14, 0, 1e-14, 0, -1e-14})
	var e WindowEvidence
	if !e.Add(flat, rough) || !e.RecommendBoundary(0, 1024) {
		t.Fatal("missed scale change")
	}
	for range 3 {
		e.Add(flat, flat)
	}
	if e.RecommendBoundary(0, 1024) || !e.RecommendBoundary(1024, 1024) {
		t.Fatal("vote or budget")
	}
	if !e.Add(flat, step) || e.EstimatedBytes <= 0 {
		t.Fatal("plateau or cost")
	}
}

func TestReferenceGainTracksScaleAndPolarity(t *testing.T) {
	x, y := make([]int32, 257), make([]int32, 257)
	for i := range x {
		x[i] = int32((i*7919)%20000) - 10000
		y[i] = -3*x[i] + 1024
	}
	if ReferenceGain(x, y) < 10 {
		t.Fatal("missed negative gain")
	}
	if ReferenceGain(x, x[:4]) != 0 || ReferenceGain(x[:16], y[:16]) != 0 || ReferenceGain(x, make([]int32, len(x))) != 0 {
		t.Fatal("unsupported reference contributed evidence")
	}
}
