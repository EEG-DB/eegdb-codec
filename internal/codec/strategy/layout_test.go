package strategy

import (
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"testing"
)

func TestDeltaEstimateUsesWireLayout(t *testing.T) {
	profile := SignalProfile{segmentDeltaMeanBits: 2, segmentDeltaP90Bits: 2}
	for _, test := range []struct{ count, size int }{{10, 3}, {64, 64}, {501, 1}} {
		samples := make([]int32, test.count)
		for i := range samples {
			samples[i] = int32(i)
		}
		data, err := deltabp.EncodeSegmentedInt32(samples, test.size)
		if err != nil {
			t.Fatal(err)
		}
		if n := estimateDeltaSignalPayload(profile, test.count, test.size, 3); n != len(data) {
			t.Fatalf("%+v: got %d, encoded %d", test, n, len(data))
		}
	}
}
