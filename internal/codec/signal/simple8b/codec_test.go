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

func TestCompressRoundTripsZeroDeltaOfDeltaBeforeNonZeroValues(t *testing.T) {
	want := []int64{-(1 << 40), 0, 1 << 40, 12, 13}
	payload, err := Compress(want)
	if err != nil {
		t.Fatalf("compress: %v", err)
	}
	got, err := Decompress(payload, len(want))
	if err != nil {
		t.Fatalf("decompress: %v", err)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("sample %d: got %d, want %d", index, got[index], want[index])
		}
	}
}

func TestSimple8bRoundTripsZeroRunsAroundSelectorBoundary(t *testing.T) {
	for _, zeroes := range []int{1, 119, 120, 121, 239, 240, 241} {
		want := make([]uint64, 0, zeroes+2)
		want = append(want, 7)
		want = append(want, make([]uint64, zeroes)...)
		want = append(want, 9)
		encoded, err := simple8bEncode(want)
		if err != nil {
			t.Fatalf("encode %d zeroes: %v", zeroes, err)
		}
		got, err := simple8bDecode(encoded, len(want))
		if err != nil {
			t.Fatalf("decode %d zeroes: %v", zeroes, err)
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("%d zeroes at %d: got %d, want %d", zeroes, index, got[index], want[index])
			}
		}
	}
}

func TestBoundedLookahead(t *testing.T) {
	for _, n := range []int{59, 60, 61, 119, 120, 121, 239, 240, 241, 16384} {
		for _, v := range []uint64{0, 1, 2} {
			values := make([]uint64, n+1)
			for i := range n {
				values[i] = v
			}
			values[n] = 1 << 48
			words, err := simple8bEncode(values)
			if err != nil || len(words) > n/30+65 {
				t.Fatalf("n=%d value=%d words=%d error=%v", n, v, len(words), err)
			}
			got, err := simple8bDecode(words, len(values))
			if err != nil {
				t.Fatal(err)
			}
			for i := range values {
				if got[i] != values[i] {
					t.Fatalf("mismatch at %d of %d", i, n)
				}
			}
		}
	}
}
