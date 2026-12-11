package codec

import (
	"slices"
	"testing"
)

func TestJointSegmentPlansRoundTripAndNeverExceedBaseline(t *testing.T) {
	values16 := make([]int16, 8192)
	values24 := make([]int32, 8192)
	var seed uint32 = 1
	for i := range values16 {
		if i < 4096 {
			values16[i] = int16(i / 8)
			values24[i] = int32(i / 8)
		} else {
			seed = seed*1664525 + 1013904223
			values16[i] = int16(seed >> 16)
			values24[i] = int32(seed&0xffffff) - 1<<23
		}
	}
	options := JointOptions{MaxBoundaries: 6, MaxSegments: 3, CPUWeightBytes: 8}
	plan16, err := PlanJointInt16(values16, 1000, 1, options)
	if err != nil {
		t.Fatal(err)
	}
	if plan16.PlannedBytes > plan16.BaselineBytes {
		t.Fatalf("INT16 plan grew: %+v", plan16)
	}
	var decoded16 []int16
	for _, part := range plan16.Segments {
		got, err := DecodeInt16Samples(part.Payload, part.Algo, part.End-part.Start)
		if err != nil {
			t.Fatal(err)
		}
		decoded16 = append(decoded16, got...)
	}
	if !slices.Equal(decoded16, values16) {
		t.Fatal("INT16 round trip mismatch")
	}

	plan24, err := PlanJointInt24(values24, 1000, 1, options)
	if err != nil {
		t.Fatal(err)
	}
	if plan24.PlannedBytes > plan24.BaselineBytes {
		t.Fatalf("INT24 plan grew: %+v", plan24)
	}
	var decoded24 []int32
	for _, part := range plan24.Segments {
		got, err := DecodeInt32Samples(part.Payload, part.Algo, part.End-part.Start)
		if err != nil {
			t.Fatal(err)
		}
		decoded24 = append(decoded24, got...)
	}
	if !slices.Equal(decoded24, values24) {
		t.Fatal("INT24 round trip mismatch")
	}
}
