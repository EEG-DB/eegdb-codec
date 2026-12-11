package bench_test

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// BenchmarkRealEDFThroughput measures the production selector without the
// exhaustive oracle setup. Mixed-rate recordings use independent aligned groups.
// File reading and full scalar/bundle round-trip validation are outside timing.
func BenchmarkRealEDFThroughput(b *testing.B) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		b.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		b.Fatal("no EDF recordings")
	}
	for _, path := range paths {
		b.Run(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), func(b *testing.B) {
			groups, err := loadThroughputGroups(path)
			if err != nil {
				b.Fatal(err)
			}
			raw, selected := int64(0), int64(0)
			for _, group := range groups {
				stats, err := runRealEDFSelector(group, codec.BlockCodecBalanced, true, false)
				if err != nil {
					b.Fatal(err)
				}
				raw += stats.rawBytes
				selected += stats.finalBytes
				b.Logf("bits=%d channels=%d rate=%g windows=%d raw=%d selected=%d", group.bits, len(group.ids), group.rate, len(group.windows), stats.rawBytes, stats.finalBytes)
			}
			b.SetBytes(raw)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var total int64
				for _, group := range groups {
					stats, err := runRealEDFSelector(group, codec.BlockCodecBalanced, false, false)
					if err != nil {
						b.Fatal(err)
					}
					total += stats.finalBytes
				}
				if total != selected {
					b.Fatalf("non-deterministic payload size: %d != %d", total, selected)
				}
			}
			b.StopTimer()
			b.ReportMetric(float64(raw), "raw-B")
			b.ReportMetric(float64(selected), "selected-B")
			b.ReportMetric(float64(raw)/float64(selected), "ratio")
			b.ReportMetric(float64(len(groups)), "rate-groups")
		})
	}
}

func loadThroughputGroups(path string) ([]*realEDFOracleDataset, error) {
	return loadRealEDFRateGroups(path, true)
}

// buildWindows is only for the separate storage-window benchmark. The complete
// codec benchmark passes false and sends every channel intact to the encoder.
func loadRealEDFRateGroups(path string, buildWindows bool) ([]*realEDFOracleDataset, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 256 {
		return nil, fmt.Errorf("short EDF header")
	}
	integer := func(a, z int) (int, error) { return strconv.Atoi(strings.TrimSpace(string(data[a:z]))) }
	n, err := integer(252, 256)
	if err != nil || n < 1 || n > 65535 {
		return nil, fmt.Errorf("invalid signal count")
	}
	header, err := integer(184, 192)
	if err != nil || header < 256+256*n || header > len(data) {
		return nil, fmt.Errorf("invalid header size")
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(string(data[244:252])), 64)
	if err != nil || seconds <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return nil, fmt.Errorf("invalid record duration")
	}
	width := 2
	if string(data[:8]) == "\xffBIOSEMI" {
		width = 3
	} else if strings.TrimSpace(string(data[:8])) != "0" {
		return nil, fmt.Errorf("unsupported EDF version")
	}
	counts := make([]int, n)
	offsets := make([]int, n)
	keep := make([]bool, n)
	recordBytes := 0
	byCount := map[int][]int{}
	for ch := 0; ch < n; ch++ {
		count, e := integer(256+216*n+ch*8, 256+216*n+(ch+1)*8)
		if e != nil || count <= 0 {
			return nil, fmt.Errorf("invalid samples per record")
		}
		counts[ch] = count
		offsets[ch] = recordBytes
		recordBytes += count * width
		label := strings.TrimSpace(string(data[256+ch*16 : 256+(ch+1)*16]))
		keep[ch] = label != "EDF Annotations" && label != "BDF Annotations"
		if keep[ch] {
			byCount[count] = append(byCount[count], ch)
		}
	}
	if (len(data)-header)%recordBytes != 0 {
		return nil, fmt.Errorf("invalid record data size")
	}
	records := (len(data) - header) / recordBytes
	declared, err := integer(236, 244)
	if err != nil || declared != -1 && declared != records {
		return nil, fmt.Errorf("record count mismatch")
	}
	var rates []int
	for count := range byCount {
		rates = append(rates, count)
	}
	sort.Ints(rates)
	var groups []*realEDFOracleDataset
	for _, count := range rates {
		channels := byCount[count]
		samples := records * count
		if value := os.Getenv("EEGDB_BENCH_MAX_WINDOWS"); buildWindows && value != "" {
			limit, err := strconv.Atoi(value)
			if err != nil || limit < 0 {
				return nil, fmt.Errorf("invalid EEGDB_BENCH_MAX_WINDOWS")
			}
			if limit > 0 {
				samples = min(samples, limit*max(1, int(math.Round(float64(count)/seconds))))
			}
		}
		if samples == 0 {
			return nil, fmt.Errorf("empty recording")
		}
		group := &realEDFOracleDataset{bits: width * 8, rate: float64(count) / seconds, ids: make([]uint16, len(channels)), rawBytes: samples * len(channels) * width}
		if width == 2 {
			group.channels16 = make([][]int16, len(channels))
		} else {
			group.channels24 = make([][]int32, len(channels))
		}
		for index, ch := range channels {
			group.ids[index] = uint16(ch)
			if width == 2 {
				group.channels16[index] = make([]int16, samples)
			} else {
				group.channels24[index] = make([]int32, samples)
			}
			for rec := 0; rec < records && rec*count < samples; rec++ {
				start := header + rec*recordBytes + offsets[ch]
				for j := 0; j < count && rec*count+j < samples; j++ {
					offset := start + j*width
					if width == 2 {
						group.channels16[index][rec*count+j] = int16(binary.LittleEndian.Uint16(data[offset:]))
					} else {
						group.channels24[index][rec*count+j] = int32(uint32(data[offset])|uint32(data[offset+1])<<8|uint32(data[offset+2])<<16) << 8 >> 8
					}
				}
			}
		}
		if buildWindows {
			windowSamples := max(1, int(math.Round(group.rate)))
			for start := 0; start < samples; start += windowSamples {
				group.windows = append(group.windows, realEDFOracleWindow{start: start, end: min(start+windowSamples, samples), scalarBytes: make([]int, len(channels)), scalarAlgos: make([]wire.Algo, len(channels))})
			}
		}
		groups = append(groups, group)
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("no signal channels")
	}
	return groups, nil
}

func TestThroughputGroupsPreserveMixedRateSamples(t *testing.T) {
	for _, width := range []int{2, 3} {
		t.Run(fmt.Sprint(width*8), func(t *testing.T) {
			const header = 1024
			data := make([]byte, header+2*7*width)
			for i := 0; i < header; i++ {
				data[i] = ' '
			}
			put := func(off, size int, text string) { copy(data[off:off+size], text) }
			put(0, 8, "0")
			if width == 3 {
				put(0, 8, "\xffBIOSEMI")
			}
			put(184, 8, "1024")
			put(236, 8, "2")
			put(244, 8, "1")
			put(252, 4, "3")
			put(256, 16, "slow")
			put(272, 16, "fast")
			put(288, 16, "EDF Annotations")
			put(256+216*3, 8, "2")
			put(256+216*3+8, 8, "4")
			put(256+216*3+16, 8, "1")
			values := []int32{-7, 8, 100, -101, 102, -103, 0, -9, 10, 104, -105, 106, -107, 0}
			for i, value := range values {
				offset := header + i*width
				data[offset] = byte(value)
				data[offset+1] = byte(value >> 8)
				if width == 3 {
					data[offset+2] = byte(value >> 16)
				}
			}
			path := filepath.Join(t.TempDir(), "mixed.edf")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			groups, err := loadThroughputGroups(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(groups) != 2 {
				t.Fatalf("groups=%d", len(groups))
			}
			expected := [][]int32{{-7, 8, -9, 10}, {100, -101, 102, -103, 104, -105, 106, -107}}
			for i, group := range groups {
				if group.rate != float64(2+2*i) || group.ids[0] != uint16(i) || len(group.windows) != 2 {
					t.Fatalf("invalid metadata: %+v", group)
				}
				for j, value := range expected[i] {
					var got int32
					if width == 2 {
						got = int32(group.channels16[0][j])
					} else {
						got = group.channels24[0][j]
					}
					if got != value {
						t.Fatalf("group=%d sample=%d got=%d want=%d", i, j, got, value)
					}
				}
			}
			// The algorithm comparison must retain both source records even if a
			// prefix limit was set for a different storage-window benchmark.
			t.Setenv("EEGDB_BENCH_MAX_WINDOWS", "1")
			complete, err := loadRealEDFRateGroups(path, false)
			if err != nil || len(complete) != len(groups) {
				t.Fatalf("complete groups: %v", err)
			}
			for i, group := range complete {
				var count int
				if width == 2 {
					count = len(group.channels16[0])
				} else {
					count = len(group.channels24[0])
				}
				if count != len(expected[i]) || group.rawBytes != len(expected[i])*width || len(group.windows) != 0 {
					t.Fatalf("complete channel was truncated or windowed: %+v", group)
				}
			}
		})
	}
}
