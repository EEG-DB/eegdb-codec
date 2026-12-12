package bench_test

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

type input struct {
	name   string
	rate   float64
	width  int
	values any
}

func inputs(tb testing.TB) []input {
	tb.Helper()
	if path := os.Getenv("EEGDB_BENCH_INPUT"); path != "" {
		data, err := readEDF(path)
		if err != nil {
			tb.Fatal(err)
		}
		return data
	}
	const n = 8192
	smooth := make([]int16, n)
	noise := make([]int16, n)
	transient := make([]int32, n)
	eeg := make([]float32, n)
	mag := make([]float64, n)
	grad := make([]float64, n)
	seed := uint32(42)
	for i := 0; i < n; i++ {
		seed = seed*1664525 + 1013904223
		wave := math.Sin(float64(i) * 2 * math.Pi * 10 / 512)
		smooth[i] = int16(1000*wave) + int16(seed%17) - 8
		noise[i] = int16(seed >> 16)
		transient[i] = int32(smooth[i]) * 128
		if i%997 == 0 {
			transient[i] = 7000000
		}
		eeg[i] = float32(wave*20e-6 + float64(int(seed%17)-8)*1e-7)
		mag[i] = wave*1e-12 + float64(int(seed%17)-8)*1e-15
		grad[i] = mag[i] * 100
	}
	return []input{{"eeg-int16", 512, 2, smooth}, {"noise-int16", 512, 2, noise}, {"transient-int24", 512, 3, transient}, {"eeg-float32", 512, 4, eeg}, {"meg-mag-float64", 512, 8, mag}, {"meg-grad-float64", 512, 8, grad}}
}
func readEDF(path string) ([]input, error) {
	d, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(d) < 256 {
		return nil, fmt.Errorf("short EDF header")
	}
	integer := func(a, z int) (int, error) { return strconv.Atoi(strings.TrimSpace(string(d[a:z]))) }
	ns, err := integer(252, 256)
	if err != nil || ns < 1 || ns > 65535 {
		return nil, fmt.Errorf("invalid EDF signal count")
	}
	header, err := integer(184, 192)
	if err != nil || header < 256+ns*256 || header > len(d) {
		return nil, fmt.Errorf("invalid EDF header length")
	}
	duration, err := strconv.ParseFloat(strings.TrimSpace(string(d[244:252])), 64)
	if err != nil || duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return nil, fmt.Errorf("invalid EDF record duration")
	}
	width := 2
	if string(d[:8]) == "\xffBIOSEMI" {
		width = 3
	} else if strings.TrimSpace(string(d[:8])) != "0" {
		return nil, fmt.Errorf("unsupported EDF version")
	}
	counts := make([]int, ns)
	keep := make([]bool, ns)
	recordBytes, samples := 0, 0
	for ch := 0; ch < ns; ch++ {
		n, e := integer(256+216*ns+ch*8, 256+216*ns+(ch+1)*8)
		if e != nil || n <= 0 {
			return nil, fmt.Errorf("invalid EDF samples per record")
		}
		counts[ch] = n
		recordBytes += n * width
		label := strings.TrimSpace(string(d[256+ch*16 : 256+(ch+1)*16]))
		keep[ch] = label != "EDF Annotations" && label != "BDF Annotations"
		if keep[ch] {
			samples = n
		}
	}
	if samples == 0 || (len(d)-header)%recordBytes != 0 {
		return nil, fmt.Errorf("invalid EDF record data")
	}
	records := (len(d) - header) / recordBytes
	declared, err := integer(236, 244)
	if err != nil || declared != -1 && declared != records {
		return nil, fmt.Errorf("EDF record count mismatch")
	}
	channels := make([]input, 0, ns)
	for ch := 0; ch < ns; ch++ {
		if keep[ch] {
			channels = append(channels, input{name: fmt.Sprintf("channel-%d-int%d", ch, width*8), rate: float64(counts[ch]) / duration, width: width, values: make([]int32, 0, records*counts[ch])})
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
					channels[i].values = append(channels[i].values.([]int32), v)
				}
				i++
			}
			pos += n * width
		}
	}
	if records == 0 {
		return nil, fmt.Errorf("empty recording")
	}
	for i := range channels {
		if width == 2 {
			source := channels[i].values.([]int32)
			values := make([]int16, len(source))
			for j, v := range source {
				values[j] = int16(v)
			}
			channels[i].values = values
		}
	}
	return channels, nil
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
			chs, err := readEDF(path)
			if err != nil || len(chs) != 1 || chs[0].width != width || chs[0].rate != 3 {
				t.Fatalf("channels=%v err=%v", chs, err)
			}
			for i, v := range want {
				got := int32(0)
				if width == 2 {
					got = int32(chs[0].values.([]int16)[i])
				} else {
					got = chs[0].values.([]int32)[i]
				}
				if got != v {
					t.Fatalf("sample %d: %d != %d", i, got, v)
				}
			}
			if err := os.WriteFile(path, data[:len(data)-1], 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readEDF(path); err == nil {
				t.Fatal("accepted truncated data")
			}
		})
	}
}

func TestReadEDFMixedRates(t *testing.T) {
	data := []byte(strings.Repeat(" ", 1024))
	put := func(off int, value string) { copy(data[off:], value) }
	put(0, "0")
	put(184, "1024")
	put(236, "2")
	put(244, "1")
	put(252, "3")
	put(256, "EEG")
	put(272, "AUX")
	put(288, "EDF Annotations")
	put(256+216*3, "3")
	put(256+216*3+8, "2")
	put(256+216*3+16, "1")
	for _, v := range []int16{1, 2, 3, 10, 11, 0, 4, 5, 6, 12, 13, 0} {
		data = binary.LittleEndian.AppendUint16(data, uint16(v))
	}
	path := filepath.Join(t.TempDir(), "mixed.EDF")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	inputs, err := readEDF(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 2 || inputs[0].rate != 3 || inputs[1].rate != 2 {
		t.Fatal("mixed-rate channels lost")
	}
	equalSamples(t, inputs[0].values.([]int16), []int16{1, 2, 3, 4, 5, 6})
	equalSamples(t, inputs[1].values.([]int16), []int16{10, 11, 12, 13})
}
