package segment

import "sort"

// Directory records independent frame starts in a validated immutable payload.
// Offsets are relative to the beginning of the payload.
type Directory []Boundary
type Boundary struct{ Sample, Offset int }

func (d Directory) Find(sample int) int {
	return sort.Search(len(d), func(i int) bool { return d[i].Sample > sample }) - 1
}

// Limit the number of stored offsets for streams with many tiny frames.
// The decoder scans at most one stride before reaching the requested frame.
func DirectoryStride(frames int) int { return 1 + (frames-1)/65536 }
