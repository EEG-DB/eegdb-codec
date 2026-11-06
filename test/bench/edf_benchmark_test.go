package bench_test

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
	"github.com/eegdb/eegdb-codec/pkg/codec"
)

// readDigitalEDF reads aligned EDF (16-bit) and BDF (24-bit) digital samples.
// Physical calibration, quantization and DC removal are deliberately absent.
func readDigitalEDF(path string) ([][]int32, int, float64, error) {
	d, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, 0, err
	}
	if len(d) < 256 {
		return nil, 0, 0, fmt.Errorf("short EDF header")
	}
	integer := func(a, z int) (int, error) { return strconv.Atoi(strings.TrimSpace(string(d[a:z]))) }
	ns, err := integer(252, 256)
	if err != nil || ns < 1 || ns > 65535 {
		return nil, 0, 0, fmt.Errorf("invalid EDF signal count")
	}
	header, err := integer(184, 192)
	if err != nil || header < 256+ns*256 || header > len(d) {
		return nil, 0, 0, fmt.Errorf("invalid EDF header length")
	}
	duration, err := strconv.ParseFloat(strings.TrimSpace(string(d[244:252])), 64)
	if err != nil || duration <= 0 {
		return nil, 0, 0, fmt.Errorf("invalid EDF record duration")
	}
	width := 2
	if string(d[:8]) == "\xffBIOSEMI" {
		width = 3
	} else if strings.TrimSpace(string(d[:8])) != "0" {
		return nil, 0, 0, fmt.Errorf("unsupported EDF version")
	}
	counts := make([]int, ns)
	keep := make([]bool, ns)
	recordBytes, samples := 0, 0
	for ch := 0; ch < ns; ch++ {
		n, e := integer(256+216*ns+ch*8, 256+216*ns+(ch+1)*8)
		if e != nil || n <= 0 {
			return nil, 0, 0, fmt.Errorf("invalid EDF samples per record")
		}
		counts[ch] = n
		recordBytes += n * width
		label := strings.TrimSpace(string(d[256+ch*16 : 256+(ch+1)*16]))
		keep[ch] = label != "EDF Annotations" && label != "BDF Annotations"
		if keep[ch] {
			if samples != 0 && samples != n {
				return nil, 0, 0, fmt.Errorf("mixed signal sample rates")
			}
			samples = n
		}
	}
	if samples == 0 || (len(d)-header)%recordBytes != 0 {
		return nil, 0, 0, fmt.Errorf("invalid EDF record data")
	}
	records := (len(d) - header) / recordBytes
	declared, err := integer(236, 244)
	if err != nil || declared != -1 && declared != records {
		return nil, 0, 0, fmt.Errorf("EDF record count mismatch")
	}
	channels := make([][]int32, 0, ns)
	for ch := 0; ch < ns; ch++ {
		if keep[ch] {
			channels = append(channels, make([]int32, 0, records*samples))
		}
	}
	pos := header
	for rec := 0; rec < records; rec++ {
		i := 0
		for ch, n := range counts {
			if keep[ch] {
				for j := 0; j < n; j++ {
					off := pos + j*width
					v := int32(int16(binary.LittleEndian.Uint16(d[off:])))
					if width == 3 {
						v = int32(uint32(d[off])|uint32(d[off+1])<<8|uint32(d[off+2])<<16) << 8 >> 8
					}
					channels[i] = append(channels[i], v)
				}
				i++
			}
			pos += n * width
		}
	}
	return channels, width * 8, float64(samples) / duration, nil
}

func TestReadDigitalEDF(t *testing.T) {
	for _, width := range []int{2, 3} {
		t.Run(fmt.Sprint(width*8), func(t *testing.T) {
			data := make([]byte, 768)
			for i := range data {
				data[i] = ' '
			}
			put := func(off, size int, value string) { copy(data[off:off+size], value) }
			put(0, 8, "0")
			if width == 3 {
				put(0, 8, "\xffBIOSEMI")
			}
			put(184, 8, "768")
			put(236, 8, "1")
			put(244, 8, "1")
			put(252, 4, "2")
			put(256, 16, "CH1")
			put(272, 16, "EDF Annotations")
			put(256+216*2, 8, "3")
			put(256+216*2+8, 8, "1")
			want := []int32{-32768, 0, 32767}
			if width == 3 {
				want = []int32{-8388608, -1, 8388607}
			}
			for _, v := range append(append([]int32{}, want...), 42) {
				for j := 0; j < width; j++ {
					data = append(data, byte(v>>uint(j*8)))
				}
			}
			path := filepath.Join(t.TempDir(), "record.edf")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			chs, bits, rate, err := readDigitalEDF(path)
			if err != nil || bits != width*8 || rate != 3 || len(chs) != 1 || len(chs[0]) != 3 {
				t.Fatalf("metadata: bits=%d rate=%v channels=%v err=%v", bits, rate, chs, err)
			}
			for i, v := range want {
				if chs[0][i] != v {
					t.Fatalf("sample %d: %d != %d", i, chs[0][i], v)
				}
			}
			if err := os.WriteFile(path, data[:len(data)-1], 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := readDigitalEDF(path); err == nil {
				t.Fatal("accepted truncated data")
			}
		})
	}
}

// BenchmarkDigitalEDF checks full/range decoding against original digital samples
// before timing. Set EEGDB_BENCH_EDF_DIR to a local EDF/BDF recording directory.
func BenchmarkDigitalEDF(b *testing.B) {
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
			chs, bits, rate, err := readDigitalEDF(path)
			if err != nil {
				b.Fatal(err)
			}
			ids := make([]uint16, len(chs))
			for i := range ids {
				ids[i] = uint16(i)
			}
			n := len(chs[0])
			raw := n * len(chs) * bits / 8
			for _, name := range []string{"rice", "lpc", "lpc-smallest", "graph"} {
				b.Run(name, func(b *testing.B) {
					encode := func() ([][]byte, error) {
						if name == "graph" {
							p, e := codec.EncodeGraphRiceInt24(chs, ids, rate)
							return [][]byte{p}, e
						}
						ps := make([][]byte, len(chs))
						for i, c := range chs {
							var e error
							if name == "lpc-smallest" {
								prepared, prepareErr := lpcrice.PrepareInt32Smallest(c)
								if prepareErr != nil {
									return nil, prepareErr
								}
								ps[i] = prepared.Encode()
							} else if name == "lpc" {
								ps[i], e = lpcrice.EncodeInt32(c)
							} else {
								ps[i], e = rice.EncodePredictiveRiceInt32(c)
							}
							if e != nil {
								return nil, e
							}
						}
						return ps, nil
					}
					ps, err := encode()
					if err != nil {
						b.Fatal(err)
					}
					size := 0
					for _, p := range ps {
						size += len(p)
					}
					for ch, want := range chs {
						for _, span := range [][2]int{{0, n}, {n / 3, min(n, n/3+int(rate))}} {
							start, end := span[0], span[1]
							var got []int32
							var e error
							if name == "graph" {
								got, e = codec.DecodeGraphRiceInt24Channel(ps[0], ch, start, end)
							} else if name == "lpc" || name == "lpc-smallest" {
								got, e = lpcrice.DecodeInt32Range(ps[ch], n, start, end)
							} else {
								got, e = rice.DecodePredictiveRiceInt32Range(ps[ch], n, start, end)
							}
							if e != nil || len(got) != end-start {
								b.Fatalf("decode ch=%d: %v", ch, e)
							}
							for i, v := range got {
								if v != want[start+i] {
									b.Fatalf("sample mismatch ch=%d index=%d", ch, start+i)
								}
							}
						}
					}
					b.ReportAllocs()
					b.SetBytes(int64(raw))
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						ps, err = encode()
						if err != nil {
							b.Fatal(err)
						}
						benchmarkPayloadSink = ps[0]
					}
					b.StopTimer()
					b.ReportMetric(float64(raw)/float64(size), "ratio")
					b.ReportMetric(float64(size)*8/float64(n*len(chs)), "bits/sample")
					b.ReportMetric(float64(size), "encoded-B")
				})
			}
		})
	}
}
