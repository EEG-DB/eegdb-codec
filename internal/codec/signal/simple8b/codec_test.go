package simple8b

import (
	"fmt"
	"testing"
)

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

func simple8bDecode(words []uint64, want int) ([]uint64, error) {
	out := make([]uint64, 0, want)
	for _, word := range words {
		selector := word >> 60
		payload := word & ((1 << 60) - 1)
		switch selector {
		case 0:
			for range 240 {
				if len(out) >= want {
					return out[:want], nil
				}
				out = append(out, 0)
			}
		case 1:
			for range 120 {
				if len(out) >= want {
					return out[:want], nil
				}
				out = append(out, 1)
			}
		default:
			bits, count := selectorBitsCount(selector)
			if bits == 0 || count == 0 {
				return nil, fmt.Errorf("invalid simple8b selector %d", selector)
			}
			mask := uint64((1 << bits) - 1)
			for j := 0; j < count; j++ {
				if len(out) >= want {
					return out[:want], nil
				}
				shift := uint(bits * j)
				out = append(out, (payload>>shift)&mask)
			}
		}
	}
	if len(out) < want {
		return nil, fmt.Errorf("simple8b decode short: got %d want %d", len(out), want)
	}
	return out[:want], nil
}

func TestRangeCrossesRunAndWordBoundaries(t *testing.T) {
	values := make([]int64, 2000)
	for i := 500; i < len(values); i++ {
		values[i] = int64(i*i - i%9)
	}
	data, err := Compress(values)
	if err != nil {
		t.Fatal(err)
	}
	for start := 0; start < len(values); start += 7 {
		end := min(start+13, len(values))
		got, err := DecompressRange(data, len(values), start, end)
		if err != nil || cap(got) != end-start {
			t.Fatalf("range %d: %v", start, err)
		}
		for i, v := range got {
			if v != values[start+i] {
				t.Fatalf("sample %d", start+i)
			}
		}
	}
}
