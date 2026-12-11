// Package sharedhuffman implements self-contained, framed shared Huffman PCM.
package sharedhuffman

import (
	"container/heap"
	"encoding/binary"
	"fmt"
	"sort"
)

const escape = int64(2147483647)
const maxSymbols = 4096
const maxCodeBits = 32

type node struct {
	symbol      int64
	weight      uint64
	left, right *node
}
type nodeHeap []*node

func (h nodeHeap) Len() int { return len(h) }
func (h nodeHeap) Less(i, j int) bool {
	if h[i].weight != h[j].weight {
		return h[i].weight < h[j].weight
	}
	return h[i].symbol < h[j].symbol
}
func (h nodeHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *nodeHeap) Push(v any)   { *h = append(*h, v.(*node)) }
func (h *nodeHeap) Pop() any     { v := (*h)[len(*h)-1]; *h = (*h)[:len(*h)-1]; return v }

type code struct {
	bits   uint32
	length uint8
}
type model struct {
	root  *node
	codes map[int64]code
}

func train(samples []int32) (*model, error) {
	counts := make(map[int64]uint64)
	for i := 1; i < len(samples); i++ {
		counts[int64(samples[i])-int64(samples[i-1])]++
	}
	type frequency struct {
		symbol int64
		count  uint64
	}
	entries := make([]frequency, 0, len(counts))
	for symbol, count := range counts {
		entries = append(entries, frequency{symbol, count})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].count != entries[j].count {
			return entries[i].count > entries[j].count
		}
		return entries[i].symbol < entries[j].symbol
	})
	h := &nodeHeap{}
	var escapes uint64 = 1
	for i, e := range entries {
		if i < maxSymbols-1 {
			heap.Push(h, &node{symbol: e.symbol, weight: e.count})
		} else {
			escapes += e.count
		}
	}
	heap.Push(h, &node{symbol: escape, weight: escapes})
	for h.Len() > 1 {
		a, b := heap.Pop(h).(*node), heap.Pop(h).(*node)
		heap.Push(h, &node{symbol: min(a.symbol, b.symbol), weight: a.weight + b.weight, left: a, right: b})
	}
	m := &model{root: heap.Pop(h).(*node), codes: make(map[int64]code)}
	var visit func(*node, uint32, uint8) error
	visit = func(n *node, bits uint32, depth uint8) error {
		if depth > maxCodeBits {
			return fmt.Errorf("shared Huffman code too deep")
		}
		if n.left == nil {
			m.codes[n.symbol] = code{bits, depth}
			return nil
		}
		if err := visit(n.left, bits, depth+1); err != nil {
			return err
		}
		return visit(n.right, bits|uint32(1)<<depth, depth+1)
	}
	if err := visit(m.root, 0, 0); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *model) marshal() []byte {
	var out []byte
	var visit func(*node)
	visit = func(n *node) {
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

func parseModel(data []byte, bits int) (*model, error) {
	pos, leaves := 0, 0
	seen := make(map[int64]bool)
	var read func(int) (*node, error)
	read = func(depth int) (*node, error) {
		if depth > maxCodeBits || pos >= len(data) {
			return nil, fmt.Errorf("invalid shared Huffman tree")
		}
		tag := data[pos]
		pos++
		if tag == 1 {
			symbol, n := binary.Varint(data[pos:])
			if n <= 0 {
				return nil, fmt.Errorf("invalid shared Huffman symbol")
			}
			pos += n
			leaves++
			limit := int64(1) << bits
			if leaves > maxSymbols || seen[symbol] || (symbol != escape && (symbol <= -limit || symbol >= limit)) {
				return nil, fmt.Errorf("invalid shared Huffman alphabet")
			}
			seen[symbol] = true
			return &node{symbol: symbol}, nil
		}
		if tag != 0 {
			return nil, fmt.Errorf("invalid shared Huffman tree tag")
		}
		left, err := read(depth + 1)
		if err != nil {
			return nil, err
		}
		right, err := read(depth + 1)
		if err != nil {
			return nil, err
		}
		return &node{left: left, right: right}, nil
	}
	root, err := read(0)
	if err != nil {
		return nil, err
	}
	if pos != len(data) || !seen[escape] {
		return nil, fmt.Errorf("invalid shared Huffman model boundary")
	}
	m := &model{root: root, codes: make(map[int64]code, leaves)}
	var buildCodes func(*node, uint32, uint8)
	buildCodes = func(n *node, bits uint32, depth uint8) {
		if n.left == nil {
			m.codes[n.symbol] = code{bits: bits, length: depth}
			return
		}
		buildCodes(n.left, bits, depth+1)
		buildCodes(n.right, bits|uint32(1)<<depth, depth+1)
	}
	buildCodes(root, 0, 0)
	return m, nil
}

// encodedSize is exact, including the first sample and final byte padding.
func (m *model) encodedSize(samples []int32) int {
	bitCount := 0
	for i := 1; i < len(samples); i++ {
		code, ok := m.codes[int64(samples[i])-int64(samples[i-1])]
		if !ok {
			code = m.codes[escape]
			bitCount += 32
		}
		bitCount += int(code.length)
	}
	return 4 + (bitCount+7)/8
}

func (m *model) encode(samples []int32) []byte {
	out := make([]byte, 4, 4+len(samples)*2)
	binary.LittleEndian.PutUint32(out, uint32(samples[0]))
	position := 0
	write := func(value uint32, width uint8) {
		for width > 0 {
			if position%8 == 0 {
				out = append(out, 0)
			}
			n := min(width, uint8(8-position%8))
			out[4+position/8] |= byte(value&((1<<n)-1)) << uint(position%8)
			position += int(n)
			value >>= n
			width -= n
		}
	}
	for i := 1; i < len(samples); i++ {
		d := int64(samples[i]) - int64(samples[i-1])
		c, ok := m.codes[d]
		if !ok {
			c = m.codes[escape]
		}
		write(c.bits, c.length)
		if !ok {
			write(uint32(int32(d)), 32)
		}
	}
	return out
}

func (m *model) decode(data []byte, count, bits, start, end int) ([]int32, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("short shared Huffman frame")
	}
	position := 0
	read := func() (bool, error) {
		if position >= 8*(len(data)-4) {
			return false, fmt.Errorf("truncated shared Huffman bits")
		}
		v := data[4+position/8]&(1<<uint(position%8)) != 0
		position++
		return v, nil
	}
	minValue, maxValue := -(int64(1) << (bits - 1)), (int64(1)<<(bits-1))-1
	previous := int64(int32(binary.LittleEndian.Uint32(data)))
	if previous < minValue || previous > maxValue {
		return nil, fmt.Errorf("shared Huffman warmup out of range")
	}
	out := make([]int32, 0, end-start)
	for i := 0; i < count; i++ {
		if i > 0 {
			n := m.root
			for n.left != nil {
				bit, err := read()
				if err != nil {
					return nil, err
				}
				if bit {
					n = n.right
				} else {
					n = n.left
				}
			}
			d := n.symbol
			if d == escape {
				var literal uint32
				for bit := 0; bit < 32; bit++ {
					v, err := read()
					if err != nil {
						return nil, err
					}
					if v {
						literal |= 1 << uint(bit)
					}
				}
				d = int64(int32(literal))
			}
			previous += d
			if previous < minValue || previous > maxValue {
				return nil, fmt.Errorf("shared Huffman sample out of range")
			}
		}
		if i >= start && i < end {
			out = append(out, int32(previous))
		}
	}
	if (position+7)/8 != len(data)-4 {
		return nil, fmt.Errorf("shared Huffman trailing bits")
	}
	if position%8 != 0 && data[len(data)-1]>>uint(position%8) != 0 {
		return nil, fmt.Errorf("shared Huffman nonzero padding")
	}
	return out, nil
}
