package sharedhuffman

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"sort"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/raw"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

const MaxSamples = 1 << 20
const MaxFrameSamples = 65536
const maxFrames = 65536
const headerSize = 24
const entrySize = 16
const maxModelBytes = 32 * 1024
const maxPayloadBytes = 16 * 1024 * 1024

type frame struct {
	algo                wire.Algo
	count, offset, size int
}

type encodedFrame struct {
	start, end int
	algo       wire.Algo
	body       []byte
}

// Decoder holds a validated immutable payload and parsed model. It is safe for
// concurrent range reads provided its input byte slice is never modified.
type Decoder struct {
	payload     []byte
	model       *model
	frames      []frame
	bits, count int
}

// Encode creates an SHF1 payload sharing one prefix-trained model across frames.
// Each frame independently falls back to raw, Delta, or predictive Rice.
func Encode(samples []int32, bits, frameSamples int) ([]byte, error) {
	if len(samples) == 0 || len(samples) > MaxSamples || (bits != 16 && bits != 24) || frameSamples < 1 || frameSamples > MaxFrameSamples {
		return nil, fmt.Errorf("invalid shared Huffman input shape")
	}
	minimumFrames := (len(samples) + frameSamples - 1) / frameSamples
	if minimumFrames > maxFrames {
		return nil, fmt.Errorf("too many shared Huffman frames")
	}
	for _, v := range samples {
		if int64(v) < -(int64(1)<<(bits-1)) || int64(v) >= (int64(1)<<(bits-1)) {
			return nil, fmt.Errorf("shared Huffman input out of range")
		}
	}
	training := max(1, min(len(samples)/4, frameSamples*32, 32768))
	m, err := train(samples[:training])
	if err != nil {
		return nil, err
	}
	tree := m.marshal()
	if len(tree) > maxModelBytes {
		return nil, fmt.Errorf("shared Huffman model too large")
	}
	frames, err := encodeFrames(samples, m, bits, frameSamples)
	if err != nil {
		return nil, err
	}
	frameCount := len(frames)
	out := make([]byte, headerSize+len(tree)+entrySize*frameCount)
	copy(out, "SHF1")
	out[4] = byte(bits)
	binary.LittleEndian.PutUint32(out[8:], uint32(len(samples)))
	binary.LittleEndian.PutUint32(out[12:], uint32(frameSamples))
	binary.LittleEndian.PutUint32(out[16:], uint32(frameCount))
	binary.LittleEndian.PutUint32(out[20:], uint32(len(tree)))
	copy(out[headerSize:], tree)
	for index, frame := range frames {
		entry := headerSize + len(tree) + index*entrySize
		out[entry] = byte(frame.algo)
		binary.LittleEndian.PutUint32(out[entry+4:], uint32(frame.end-frame.start))
		binary.LittleEndian.PutUint32(out[entry+8:], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[entry+12:], uint32(len(frame.body)))
		out = append(out, frame.body...)
	}
	out = binary.LittleEndian.AppendUint32(out, crc32.ChecksumIEEE(out))
	return out, nil
}

func encodeFrames(samples []int32, m *model, bits, frameSamples int) ([]encodedFrame, error) {
	ranges := planFrameRanges(samples, m, bits, frameSamples)
	minimumFrames := (len(samples) + frameSamples - 1) / frameSamples
	if len(ranges) < minimumFrames || len(ranges) > maxFrames {
		return nil, fmt.Errorf("invalid shared Huffman frame plan")
	}
	frames := make([]encodedFrame, 0, len(ranges))
	for _, bounds := range ranges {
		values := samples[bounds[0]:bounds[1]]
		body, algo, err := baseline(values, bits)
		if err != nil {
			return nil, err
		}
		if m.encodedSize(values) < len(body) {
			body, algo = m.encode(values), wire.AlgoSharedHuffman
		}
		frames = append(frames, encodedFrame{start: bounds[0], end: bounds[1], algo: algo, body: body})
	}
	return frames, nil
}

// planFrameRanges keeps frameSamples as the maximum independent-decode span,
// but moves boundaries to expensive residual transitions. A bounded candidate
// set and dynamic programming account for directory, warmup and byte-padding
// costs without repeatedly invoking the full candidate codec suite.
func planFrameRanges(samples []int32, m *model, bits, frameSamples int) [][2]int {
	if len(samples) <= frameSamples {
		return [][2]int{{0, len(samples)}}
	}
	quantum := max(1, frameSamples/4)
	deltaBits := make([]int, len(samples))
	prefixBits := make([]int64, len(samples)+1)
	for i := 1; i < len(samples); i++ {
		delta := int64(samples[i]) - int64(samples[i-1])
		c, ok := m.codes[delta]
		if !ok {
			c = m.codes[escape]
			deltaBits[i] = int(c.length) + 32
		} else {
			deltaBits[i] = int(c.length)
		}
		prefixBits[i+1] = prefixBits[i] + int64(deltaBits[i])
	}
	candidateSet := map[int]struct{}{0: {}, len(samples): {}}
	for lo := quantum; lo < len(samples); lo += quantum {
		candidateSet[lo] = struct{}{}
		hi := min(lo+quantum, len(samples))
		peak := lo
		for i := lo + 1; i < hi; i++ {
			if deltaBits[i] > deltaBits[peak] {
				peak = i
			}
		}
		candidateSet[peak] = struct{}{}
	}
	candidates := make([]int, 0, len(candidateSet))
	for position := range candidateSet {
		candidates = append(candidates, position)
	}
	sort.Ints(candidates)
	const infinity = int64(^uint64(0) >> 1)
	cost := make([]int64, len(candidates))
	previous := make([]int, len(candidates))
	frames := make([]int, len(candidates))
	for i := range cost {
		cost[i], previous[i] = infinity, -1
	}
	cost[0] = 0
	for endIndex := 1; endIndex < len(candidates); endIndex++ {
		end := candidates[endIndex]
		for startIndex := endIndex - 1; startIndex >= 0; startIndex-- {
			start := candidates[startIndex]
			count := end - start
			if count > frameSamples {
				break
			}
			if cost[startIndex] == infinity || (count < quantum && end != len(samples)) {
				continue
			}
			residualBits := prefixBits[end] - prefixBits[start+1]
			huffmanBytes := int64(4) + (residualBits+7)/8
			// Raw is the only universally bounded fallback needed by the planner;
			// the selected ranges still compare exact Raw, Delta, Rice and Huffman.
			rawBytes := int64(count * (bits / 8))
			if huffmanBytes > rawBytes {
				huffmanBytes = rawBytes
			}
			candidateCost := cost[startIndex] + entrySize + huffmanBytes
			candidateFrames := frames[startIndex] + 1
			if candidateCost < cost[endIndex] || (candidateCost == cost[endIndex] && candidateFrames < frames[endIndex]) {
				cost[endIndex] = candidateCost
				previous[endIndex] = startIndex
				frames[endIndex] = candidateFrames
			}
		}
	}
	if previous[len(candidates)-1] < 0 {
		var fixed [][2]int
		for start := 0; start < len(samples); start += frameSamples {
			fixed = append(fixed, [2]int{start, min(start+frameSamples, len(samples))})
		}
		return fixed
	}
	ranges := make([][2]int, 0, frames[len(candidates)-1])
	for at := len(candidates) - 1; at > 0; at = previous[at] {
		start := previous[at]
		ranges = append(ranges, [2]int{candidates[start], candidates[at]})
	}
	for left, right := 0, len(ranges)-1; left < right; left, right = left+1, right-1 {
		ranges[left], ranges[right] = ranges[right], ranges[left]
	}
	return ranges
}

func baseline(samples []int32, bits int) ([]byte, wire.Algo, error) {
	var body, delta, predictive []byte
	var err error
	if bits == 16 {
		values := make([]int16, len(samples))
		for i, v := range samples {
			values[i] = int16(v)
		}
		body = raw.EncodeInt16(values)
		delta, err = deltabp.DeltaBitPackCompress(values)
		if err == nil {
			predictive, err = rice.EncodePredictiveRiceInt16(values)
		}
	} else {
		body, err = raw.EncodeInt24(samples)
		if err == nil {
			delta, err = deltabp.DeltaBitPackCompressInt32(samples)
		}
		if err == nil {
			predictive, err = rice.EncodePredictiveRiceInt32(samples)
		}
	}
	if err != nil {
		return nil, 0, err
	}
	algo := wire.AlgoNone
	if len(delta) < len(body) {
		body, algo = delta, wire.AlgoDeltaBitPack
	}
	if len(predictive) < len(body) {
		body, algo = predictive, wire.AlgoPredictiveRice
	}
	return body, algo, nil
}

// Open validates lengths, bounds, checksum, alphabet and the entire directory
// before any output allocation. It does not decode unrelated frames.
func Open(payload []byte, bits, numSamples int) (*Decoder, error) {
	return OpenPayload(payload, bits, numSamples, true)
}
func OpenPayload(payload []byte, bits, numSamples int, verify bool) (*Decoder, error) {
	if len(payload) < headerSize+4 || len(payload) > maxPayloadBytes || string(payload[:4]) != "SHF1" || (bits != 16 && bits != 24) || int(payload[4]) != bits || payload[5] != 0 || payload[6] != 0 || payload[7] != 0 {
		return nil, fmt.Errorf("invalid SHF1 header")
	}
	if numSamples < 1 || numSamples > MaxSamples || uint64(binary.LittleEndian.Uint32(payload[8:])) != uint64(numSamples) {
		return nil, fmt.Errorf("SHF1 sample count mismatch")
	}
	frameSamples := int(binary.LittleEndian.Uint32(payload[12:]))
	count := int(binary.LittleEndian.Uint32(payload[16:]))
	treeBytes := int(binary.LittleEndian.Uint32(payload[20:]))
	if frameSamples < 1 || frameSamples > MaxFrameSamples {
		return nil, fmt.Errorf("invalid SHF1 layout")
	}
	minimumFrames := (numSamples + frameSamples - 1) / frameSamples
	if count < minimumFrames || count > maxFrames || count > numSamples || treeBytes < 2 || treeBytes > maxModelBytes {
		return nil, fmt.Errorf("invalid SHF1 layout")
	}
	dataStart := headerSize + treeBytes + entrySize*count
	if dataStart > len(payload)-4 {
		return nil, fmt.Errorf("truncated SHF1 directory")
	}
	if verify && crc32.ChecksumIEEE(payload[:len(payload)-4]) != binary.LittleEndian.Uint32(payload[len(payload)-4:]) {
		return nil, fmt.Errorf("SHF1 checksum mismatch")
	}
	m, err := parseModel(payload[headerSize:headerSize+treeBytes], bits)
	if err != nil {
		return nil, err
	}
	d := &Decoder{payload: payload, model: m, bits: bits, count: numSamples, frames: make([]frame, 0, count)}
	next, decodedSamples := dataStart, 0
	for i := 0; i < count; i++ {
		entry := payload[headerSize+treeBytes+i*entrySize : headerSize+treeBytes+(i+1)*entrySize]
		algo := wire.Algo(entry[0])
		if entry[1] != 0 || entry[2] != 0 || entry[3] != 0 {
			return nil, fmt.Errorf("invalid SHF1 frame flags")
		}
		if algo != wire.AlgoSharedHuffman && algo != wire.AlgoNone && algo != wire.AlgoDeltaBitPack && algo != wire.AlgoPredictiveRice {
			return nil, fmt.Errorf("invalid SHF1 fallback algorithm")
		}
		n := int(binary.LittleEndian.Uint32(entry[4:]))
		offset, size := uint64(binary.LittleEndian.Uint32(entry[8:])), uint64(binary.LittleEndian.Uint32(entry[12:]))
		if n < 1 || n > frameSamples || decodedSamples+n > numSamples || offset != uint64(next) || size == 0 || offset+size > uint64(len(payload)-4) {
			return nil, fmt.Errorf("invalid SHF1 frame span")
		}
		d.frames = append(d.frames, frame{algo, n, next, int(size)})
		decodedSamples += n
		next += int(size)
	}
	if decodedSamples != numSamples || next != len(payload)-4 {
		return nil, fmt.Errorf("SHF1 trailing data")
	}
	return d, nil
}

func (d *Decoder) DecodeRange(start, end int) ([]int32, error) {
	if start < 0 || end < start || end > d.count {
		return nil, fmt.Errorf("invalid SHF1 range")
	}
	out := make([]int32, 0, end-start)
	base := 0
	for _, f := range d.frames {
		lo, hi := max(0, start-base), min(f.count, end-base)
		if lo < hi {
			body := d.payload[f.offset : f.offset+f.size]
			var values []int32
			var err error
			if f.algo == wire.AlgoSharedHuffman {
				values, err = d.model.decode(body, f.count, d.bits, lo, hi)
			} else if d.bits == 16 {
				var v []int16
				switch f.algo {
				case wire.AlgoNone:
					v, err = raw.DecodeInt16Range(body, f.count, lo, hi)
				case wire.AlgoDeltaBitPack:
					v, err = deltabp.DecodeSegmentedInt16Range(body, f.count, lo, hi)
				case wire.AlgoPredictiveRice:
					v, err = rice.DecodePredictiveRiceInt16Range(body, f.count, lo, hi)
				}
				values = make([]int32, len(v))
				for i, x := range v {
					values[i] = int32(x)
				}
			} else {
				switch f.algo {
				case wire.AlgoNone:
					values, err = raw.DecodeInt24Range(body, f.count, lo, hi)
				case wire.AlgoDeltaBitPack:
					values, err = deltabp.DecodeSegmentedInt32Range(body, f.count, lo, hi)
				case wire.AlgoPredictiveRice:
					values, err = rice.DecodePredictiveRiceInt32Range(body, f.count, lo, hi)
				}
			}
			if err != nil {
				return nil, err
			}
			out = append(out, values...)
		}
		base += f.count
		if base >= end {
			break
		}
	}
	return out, nil
}

func DecodeInt16Range(payload []byte, numSamples, start, end int) ([]int16, error) {
	d, err := Open(payload, 16, numSamples)
	if err != nil {
		return nil, err
	}
	v, err := d.DecodeRange(start, end)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(v))
	for i, x := range v {
		out[i] = int16(x)
	}
	return out, nil
}
func DecodeInt24Range(payload []byte, numSamples, start, end int) ([]int32, error) {
	d, err := Open(payload, 24, numSamples)
	if err != nil {
		return nil, err
	}
	return d.DecodeRange(start, end)
}
