package bench_test

import (
	"container/heap"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eegdb/eegdb-codec/pkg/codec"
)

// Offline experimental tree format. Every symbol absent from training uses
// an escape followed by a signed 32-bit literal. No production codec ID.
const huffEscape = int64(math.MaxInt32)

type huffNode struct {
	symbol      int64
	weight      uint64
	left, right *huffNode
}
type huffHeap []*huffNode

func (h huffHeap) Len() int { return len(h) }
func (h huffHeap) Less(i, j int) bool {
	if h[i].weight != h[j].weight {
		return h[i].weight < h[j].weight
	}
	return h[i].symbol < h[j].symbol
}
func (h huffHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *huffHeap) Push(v any)   { *h = append(*h, v.(*huffNode)) }
func (h *huffHeap) Pop() any     { a := *h; v := a[len(a)-1]; *h = a[:len(a)-1]; return v }

type huffModel struct {
	root  *huffNode
	codes map[int64][]bool
}

func trainHuffman(counts map[int64]uint64) *huffModel {
	h := &huffHeap{}
	heap.Push(h, &huffNode{symbol: huffEscape, weight: 1})
	for symbol, count := range counts {
		heap.Push(h, &huffNode{symbol: symbol, weight: count})
	}
	for h.Len() > 1 {
		a, b := heap.Pop(h).(*huffNode), heap.Pop(h).(*huffNode)
		heap.Push(h, &huffNode{symbol: min(a.symbol, b.symbol), weight: a.weight + b.weight, left: a, right: b})
	}
	m := &huffModel{root: heap.Pop(h).(*huffNode), codes: make(map[int64][]bool)}
	var visit func(*huffNode, []bool)
	visit = func(n *huffNode, path []bool) {
		if n.left == nil {
			m.codes[n.symbol] = append([]bool(nil), path...)
			return
		}
		visit(n.left, append(append([]bool(nil), path...), false))
		visit(n.right, append(append([]bool(nil), path...), true))
	}
	visit(m.root, nil)
	return m
}
func (m *huffModel) marshal() []byte {
	var out []byte
	var visit func(*huffNode)
	visit = func(n *huffNode) {
		if n.left == nil {
			out = append(out, 1)
			out = binary.AppendVarint(out, n.symbol)
			return
		}
		out = append(out, 0)
		visit(n.left)
		visit(n.right)
	}
	visit(m.root)
	return out
}
func readHuffman(data []byte) (*huffModel, error) {
	pos := 0
	var read func(int) (*huffNode, error)
	read = func(depth int) (*huffNode, error) {
		if pos >= len(data) || depth > 128 {
			return nil, fmt.Errorf("invalid tree")
		}
		tag := data[pos]
		pos++
		if tag == 1 {
			symbol, n := binary.Varint(data[pos:])
			if n <= 0 {
				return nil, fmt.Errorf("invalid symbol")
			}
			pos += n
			return &huffNode{symbol: symbol}, nil
		}
		if tag != 0 {
			return nil, fmt.Errorf("invalid tag")
		}
		a, err := read(depth + 1)
		if err != nil {
			return nil, err
		}
		b, err := read(depth + 1)
		return &huffNode{left: a, right: b}, err
	}
	root, err := read(0)
	if err != nil {
		return nil, err
	}
	if pos != len(data) {
		return nil, fmt.Errorf("trailing tree")
	}
	return &huffModel{root: root}, nil
}
func huffSymbols(samples []int32, delta bool) map[int64]uint64 {
	counts := make(map[int64]uint64)
	for i := 1; i < len(samples); i++ {
		v := int64(samples[i])
		if delta {
			v -= int64(samples[i-1])
		}
		counts[v]++
	}
	return counts
}

// Each block contains count + first sample, then bitstream. Transform/model
// identity is supplied by the experiment; production framing is not specified.
func (m *huffModel) encode(samples []int32, delta bool) ([]byte, int) {
	out := make([]byte, 8)
	binary.LittleEndian.PutUint32(out, uint32(len(samples)))
	binary.LittleEndian.PutUint32(out[4:], uint32(samples[0]))
	bitpos, escapes := 0, 0
	write := func(v bool) {
		if bitpos%8 == 0 {
			out = append(out, 0)
		}
		if v {
			out[8+bitpos/8] |= 1 << uint(bitpos%8)
		}
		bitpos++
	}
	for i := 1; i < len(samples); i++ {
		v := int64(samples[i])
		if delta {
			v -= int64(samples[i-1])
		}
		code, ok := m.codes[v]
		if !ok {
			code = m.codes[huffEscape]
			escapes++
		}
		for _, bit := range code {
			write(bit)
		}
		if !ok {
			for bit := 0; bit < 32; bit++ {
				write(uint32(int32(v))&(1<<uint(bit)) != 0)
			}
		}
	}
	return out, escapes
}
func (m *huffModel) decode(data []byte, delta bool) ([]int32, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("short block")
	}
	n := int(binary.LittleEndian.Uint32(data))
	if n < 1 || n > 1<<20 {
		return nil, fmt.Errorf("invalid length")
	}
	out := make([]int32, n)
	out[0] = int32(binary.LittleEndian.Uint32(data[4:]))
	pos := 0
	read := func() (bool, error) {
		if 8+pos/8 >= len(data) {
			return false, fmt.Errorf("truncated stream")
		}
		v := data[8+pos/8]&(1<<uint(pos%8)) != 0
		pos++
		return v, nil
	}
	for i := 1; i < n; i++ {
		node := m.root
		for node.left != nil {
			bit, err := read()
			if err != nil {
				return nil, err
			}
			if bit {
				node = node.right
			} else {
				node = node.left
			}
		}
		v := node.symbol
		if v == huffEscape {
			var literal uint32
			for bit := 0; bit < 32; bit++ {
				b, err := read()
				if err != nil {
					return nil, err
				}
				if b {
					literal |= 1 << uint(bit)
				}
			}
			v = int64(int32(literal))
		}
		if delta {
			v += int64(out[i-1])
		}
		out[i] = int32(v)
	}
	return out, nil
}

func TestHuffmanExperimentRoundTrip(t *testing.T) {
	for _, delta := range []bool{false, true} {
		m := trainHuffman(huffSymbols([]int32{1, 1, 2, 3, 1}, delta))
		decoder, err := readHuffman(m.marshal())
		if err != nil {
			t.Fatal(err)
		}
		for _, samples := range [][]int32{{1}, {2, 2, 2}, {-8388608, 8388607, -123, 10000}, {0, 1, 2, 3, 1}} {
			blob, _ := m.encode(samples, delta)
			got, err := decoder.decode(blob, delta)
			if err != nil || !equalInt32(samples, got) {
				t.Fatalf("delta=%v samples=%v err=%v", delta, samples, err)
			}
		}
	}
}

func TestRealEDFHuffman(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no EDF files", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			channels, sourceBits, rate, err := readDigitalEDF(path)
			if err != nil {
				t.Fatal(err)
			}
			step := max(1, int(math.Round(rate)))
			trainEnd := min(32*step, (len(channels[0])/4/step)*step)
			if trainEnd < step {
				t.Skip("too short")
			}
			t.Logf("train=%d seconds holdout samples/channel=%d; tables trained only on prefix, charged once to holdout", trainEnd/step, len(channels[0])-trainEnd)
			var baselineBytes int64
			for _, channel := range channels {
				selector := codec.NewAdaptiveSelector(1, codec.BlockCodecSmallest)
				for start := 0; start < len(channel); start += step {
					chunk := channel[start:min(start+step, len(channel))]
					size := 0
					if sourceBits == 16 {
						v := make([]int16, len(chunk))
						for i, x := range chunk {
							v[i] = int16(x)
						}
						result, e := selector.EncodeInt16(0, v, rate)
						err = e
						size = len(result.Payload)
					} else {
						result, e := selector.EncodeInt24(0, chunk, rate)
						err = e
						size = len(result.Payload)
					}
					if err != nil {
						t.Fatal(err)
					}
					if start >= trainEnd {
						baselineBytes += int64(size)
					}
				}
			}
			n := int64(len(channels) * (len(channels[0]) - trainEnd))
			t.Logf("smallest scalar baseline=%.4f bit/sample bytes=%d", 8*float64(baselineBytes)/float64(n), baselineBytes)
			for _, delta := range []bool{false, true} {
				for _, shared := range []bool{false, true} {
					var total, models, escapes int64
					var encodeTime, decodeTime time.Duration
					for _, channel := range channels {
						var model, decoder *huffModel
						if shared {
							model = trainHuffman(huffSymbols(channel[:trainEnd], delta))
							blob := model.marshal()
							models += int64(len(blob) + 4)
							total += int64(len(blob) + 4)
							decoder, err = readHuffman(blob)
							if err != nil {
								t.Fatal(err)
							}
						}
						for start := trainEnd; start < len(channel); start += step {
							chunk := channel[start:min(start+step, len(channel))]
							begin := time.Now()
							if !shared {
								model = trainHuffman(huffSymbols(chunk, delta))
							}
							payload, missing := model.encode(chunk, delta)
							var table []byte
							if !shared {
								table = model.marshal()
								models += int64(len(table) + 4)
								total += int64(len(table) + 4)
							}
							encodeTime += time.Since(begin)
							begin = time.Now()
							if !shared {
								decoder, err = readHuffman(table)
								if err != nil {
									t.Fatal(err)
								}
							}
							got, e := decoder.decode(payload, delta)
							decodeTime += time.Since(begin)
							if e != nil || !equalInt32(chunk, got) {
								t.Fatal("round trip", e)
							}
							total += int64(len(payload))
							escapes += int64(missing)
						}
					}
					t.Logf("delta=%v shared=%v bps=%.4f model=%d B escapes=%.3f%% saving_vs_scalar=%.2f%% encode=%.2f decode=%.2f MB/s", delta, shared, 8*float64(total)/float64(n), models, 100*float64(escapes)/float64(n), 100*(1-float64(total)/float64(baselineBytes)), float64(n)*float64(sourceBits/8)/encodeTime.Seconds()/1e6, float64(n)*float64(sourceBits/8)/decodeTime.Seconds()/1e6)
					if shared {
						// Conservative complete-recording accounting: store the training
						// prefix uncompressed and transmit a length-delimited tree once
						// per channel. Chunk transform/model IDs are not yet specified.
						prefix := int64(len(channels) * trainEnd * (sourceBits / 8))
						fullSamples := int64(len(channels) * len(channels[0]))
						t.Logf("shared delta=%v full-recording with raw training prefix: bytes=%d bps=%.4f", delta, total+prefix, 8*float64(total+prefix)/float64(fullSamples))
					}
				}
			}
		})
	}
}
