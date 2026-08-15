package simple8b

import "testing"

func TestCompressRejectsDeltaThatExceedsSimple8bWord(t *testing.T) {
	if _, err := Compress([]int64{0, 1 << 60}); err == nil {
		t.Fatal("expected an error for a zigzag delta wider than 60 bits")
	}
}

func TestCompressRoundTripsBoundaryDeltas(t *testing.T) {
	for _, want := range [][]int64{{0, 1<<59 - 1}, {0, -(1 << 59)}} {
		payload, err := Compress(want)
		if err != nil {
			t.Fatalf("compress boundary values %v: %v", want, err)
		}
		got, err := Decompress(payload, len(want))
		if err != nil {
			t.Fatalf("decompress boundary values %v: %v", want, err)
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("sample %d: got %d, want %d", index, got[index], want[index])
			}
		}
	}
}
