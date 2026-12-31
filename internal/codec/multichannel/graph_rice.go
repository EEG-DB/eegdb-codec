package multichannel

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"slices"
	"sync"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
)

const (
	grrbMagic           = "GRRB"
	grrbVersion         = 1
	grrbEntrySize       = 16
	grrbHeaderFixedSize = 16
	grrbNoParent        = uint16(math.MaxUint16)
	graphCoeffShift     = 12
	GraphCoeffOne       = int32(1 << graphCoeffShift)
	graphCoeffLimit     = int32(8 << graphCoeffShift)

	// graphRiceParentWindow：父通道只在前 K 路（外加通道 0）中搜索，复杂度 O(n·K)。
	graphRiceParentWindow     = 8
	graphRiceExactParents     = 2
	graphRiceProbeTransitions = 96
	graphRiceFramedMagic      = "GRF2"
	graphRiceFramedHeader     = 16
)

type graphRiceEntry struct {
	ChannelID uint16
	Parent    uint16
	Offset    uint32
	Size      uint32
	CoeffQ12  int32
}

// GraphRiceHeader describes a parsed adaptive graph-residual Rice bundle.
type GraphRiceHeader struct {
	BitsPerSample   uint8
	ChannelIDs      []uint16
	Parents         []uint16
	CoefficientsQ12 []int32
	Pairs           []GraphPair
	dependencies    []graphDeps
	SampleRate      uint32
	NumSamples      uint32
	Payloads        [][]byte
}

func grrbHeaderSize(numChannels int) int {
	return grrbHeaderFixedSize + numChannels*grrbEntrySize + 4 // + header CRC
}

// GraphSearch selects encoder work only. The decoder reads the existing GRF2 frame lengths.
type GraphSearch uint8

const (
	StandardGraph GraphSearch = iota
	ArchiveGraph
	RangeGraph
)

func (search GraphSearch) FrameSamples(rate float64) int {
	n := max(256, min(2048, int(math.Round(rate))))
	if search == ArchiveGraph {
		return max(n, 1024)
	}
	return n
}

func (search GraphSearch) parentWindow() int {
	if search == ArchiveGraph {
		return 64
	}
	return graphRiceParentWindow
}

type graphTransition struct {
	i     int
	delta int64
}

// graphScore compares the total transition error in each polarity. The same
// polarity must hold across the probe. At most 96 signed 32-bit differences
// of differences fit comfortably into the uint64 accumulators.
func graphScore[T ~int16 | ~int32](probe []graphTransition, reference []T, search GraphSearch) uint64 {
	var direct, inverse uint64
	for _, t := range probe {
		i, x := t.i, t.delta
		y := int64(reference[i]) - int64(reference[i-1])
		direct += uint64(max(x-y, y-x))
		if search == ArchiveGraph {
			inverse += uint64(max(x+y, -x-y))
		}
	}
	if search == ArchiveGraph {
		return min(direct, inverse)
	}
	return direct
}

// EncodeGraphRiceInt16 encodes aligned int16 EEG channels using adaptive
// parent-channel residuals and predictive Rice payloads.
func EncodeGraphRiceInt16(channels [][]int16, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	return EncodeGraphRiceInt16WithSearch(channels, channelIDs, sampleRate, StandardGraph)
}

func EncodeGraphRiceInt16WithSearch(channels [][]int16, channelIDs []uint16, sampleRate float64, search GraphSearch) ([]byte, error) {
	return encodeGraphRiceFramed(channels, channelIDs, 16, sampleRate, search)
}

// EncodeGraphRiceInt24 encodes aligned int24 EEG channels.
func EncodeGraphRiceInt24(channels [][]int32, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	return EncodeGraphRiceInt24WithSearch(channels, channelIDs, sampleRate, StandardGraph)
}

func EncodeGraphRiceInt24WithSearch(channels [][]int32, channelIDs []uint16, sampleRate float64, search GraphSearch) ([]byte, error) {
	return encodeGraphRiceFramed(channels, channelIDs, 24, sampleRate, search)
}

type graphEncoder struct {
	cost             rice.Competition
	residual, winner []int32
	dependencies     []graphDeps
}

// encodeGraphRiceFrame encodes one GRF2 frame. GRRB is an internal frame
// representation, not an accepted top-level bundle format.
func encodeGraphRiceFrame(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64, search GraphSearch) ([]byte, error) {
	var encoder graphEncoder
	return encoder.appendFrame(nil, channels, channelIDs, bits, sampleRate, search)
}

func (enc *graphEncoder) appendFrame(dst []byte, channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64, search GraphSearch) ([]byte, error) {
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("grrb: channel data/id count mismatch")
	}
	nCh := len(channels)
	if nCh < 2 || nCh > 65535 {
		return nil, fmt.Errorf("grrb: channel count %d out of range", nCh)
	}
	n := len(channels[0])
	if n == 0 {
		return nil, fmt.Errorf("grrb: empty samples")
	}
	for i, ch := range channels {
		if len(ch) != n {
			return nil, fmt.Errorf("grrb: channel %d length %d != %d", i, len(ch), n)
		}
	}

	// Reserve the directory and backfill it by offset as winning payloads
	// are appended. A growing slice can move the directory at any append.
	start := len(dst)
	dst = append(dst, make([]byte, grrbHeaderSize(nCh))...)
	copy(dst[start:], grrbMagic)
	dst[start+4], dst[start+5] = grrbVersion, bits
	binary.LittleEndian.PutUint16(dst[start+6:], uint16(nCh))
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	binary.LittleEndian.PutUint32(dst[start+8:], rate)
	binary.LittleEndian.PutUint32(dst[start+12:], uint32(n))

	cost := &enc.cost
	enc.residual = frameSlice(enc.residual, n)
	enc.winner = frameSlice(enc.winner, n)
	residual, winner := enc.residual, enc.winner
	archive := search == ArchiveGraph && nCh >= 3 && n >= 64
	if archive || search == RangeGraph {
		enc.dependencies = frameSlice(enc.dependencies, nCh)
	}
	for ch := 0; ch < nCh; ch++ {
		cost.Reset()
		if _, err := cost.Consider(channels[ch]); err != nil {
			return nil, err
		}
		bestSamples := channels[ch]
		bestParent := grrbNoParent
		bestCoeff := int32(0)
		var pair GraphPair

		tryParent := func(parent int, coeff int32) error {
			src, ref := channels[ch], channels[parent]
			if coeff == GraphCoeffOne {
				for i := 0; i < n; i++ {
					residual[i] = src[i] - ref[i]
				}
			} else {
				for i := 0; i < n; i++ {
					residual[i] = src[i] - GraphScaleSample(ref[i], coeff)
				}
			}
			// A random single-channel read must reconstruct every ancestor.
			// Charge one bit per 16 samples for each additional stream.
			penalty := 0
			if search == RangeGraph {
				penalty = enc.dependencies[parent].count() * ((n + 127) / 128)
			}
			improved, err := cost.ConsiderWithPenalty(residual, penalty)
			if err != nil {
				return err
			}
			if improved {
				winner, residual = residual, winner
				bestSamples = winner
				bestParent = uint16(parent)
				bestCoeff = coeff
			}
			return nil
		}

		// Always try channel 0 as a global reference.
		tryParentCoefficients := func(parent int) error {
			if (archive || search == RangeGraph) && enc.dependencies[parent].count() >= graphMaxDependencies {
				return nil
			}
			coeff, alternate := GraphFits(channels[ch], channels[parent], search)
			if coeff != 0 {
				if err := tryParent(parent, coeff); err != nil {
					return err
				}
			}
			if coeff != GraphCoeffOne {
				if err := tryParent(parent, GraphCoeffOne); err != nil {
					return err
				}
			}
			if alternate != 0 {
				return tryParent(parent, alternate)
			}
			return nil
		}
		if ch > 0 {
			if err := tryParentCoefficients(0); err != nil {
				return nil, err
			}
			parents := GraphParents(channels, ch, search)
			for _, parent := range parents {
				if parent < 0 {
					continue
				}
				if err := tryParentCoefficients(parent); err != nil {
					return nil, err
				}
			}
			if archive {
				if p, ok := ProbeGraphPair(channels, ch, parents); ok && enc.dependencies[p.A].merge(enc.dependencies[p.B]).count() < graphMaxDependencies {
					a, b := channels[p.A], channels[p.B]
					for i, v := range channels[ch] {
						residual[i] = v - p.Predict(a[i], b[i])
					}
					improved, err := cost.Consider(residual)
					if err != nil {
						return nil, err
					}
					if improved {
						bestSamples, bestParent, bestCoeff, pair = residual, uint16(p.A), p.X, p
					}
				}
			}
		}
		pos := len(dst)
		dst = cost.AppendTo(dst, bestSamples)
		size := uint32(len(dst) - pos)
		if archive || search == RangeGraph {
			enc.dependencies[ch] = ownDependency(ch)
			if bestParent != grrbNoParent {
				enc.dependencies[ch] = enc.dependencies[ch].merge(enc.dependencies[bestParent])
			}
		}
		if archive {
			if size > math.MaxUint16 {
				return nil, fmt.Errorf("grrb: archive stream exceeds size limit")
			}
			if pair.Y != 0 {
				dst[start+4] = graphPairVersion
				enc.dependencies[ch] = enc.dependencies[ch].merge(enc.dependencies[pair.B])
				size |= uint32(pair.B+1) << 16
				bestCoeff = int32(uint16(pair.X)) | pair.Y<<16
			}
		}
		entry := dst[start+grrbHeaderFixedSize+ch*grrbEntrySize:]
		binary.LittleEndian.PutUint16(entry, channelIDs[ch])
		binary.LittleEndian.PutUint16(entry[2:], bestParent)
		binary.LittleEndian.PutUint32(entry[4:], uint32(pos-start))
		binary.LittleEndian.PutUint32(entry[8:], size)
		binary.LittleEndian.PutUint32(entry[12:], uint32(bestCoeff))
	}
	hdrCRCOff := start + grrbHeaderFixedSize + nCh*grrbEntrySize
	binary.LittleEndian.PutUint32(dst[hdrCRCOff:], crc32.ChecksumIEEE(dst[start:hdrCRCOff]))
	return binary.LittleEndian.AppendUint32(dst, crc32.ChecksumIEEE(dst[start:])), nil
}

// GraphParents shortlists two preceding channels for both estimation and encoding.
// Channel zero is always evaluated separately as the global reference.
func GraphParents[T ~int16 | ~int32](channels [][]T, end int, search GraphSearch) [graphRiceExactParents]int {
	values := channels[end]
	first := max(1, end-search.parentWindow())
	selected := [graphRiceExactParents]int{-1, -1}
	if len(values) < 2 || first >= end {
		return selected
	}
	var probe [graphRiceProbeTransitions]graphTransition
	n := min(len(values)-1, len(probe))
	for sample := range n {
		i := 1 + sample*(len(values)-2)/max(1, n-1)
		probe[sample] = graphTransition{i, int64(values[i]) - int64(values[i-1])}
	}
	scores := [graphRiceExactParents]uint64{math.MaxUint64, math.MaxUint64}
	for parent := first; parent < end; parent++ {
		if len(channels[parent]) != len(values) {
			continue
		}
		score := graphScore(probe[:n], channels[parent], search)
		for slot := range selected {
			if score >= scores[slot] {
				continue
			}
			for move := len(selected) - 1; move > slot; move-- {
				selected[move], scores[move] = selected[move-1], scores[move-1]
			}
			selected[slot], scores[slot] = parent, score
			break
		}
	}
	return selected
}

// encodeGraphRiceFramed relearns the parent channel and Q12 coefficient for
// every time frame.
func encodeGraphRiceFramed[T int16 | int32](channels [][]T, channelIDs []uint16, bits uint8, sampleRate float64, search GraphSearch) ([]byte, error) {
	if len(channels) < 2 || len(channels) > 65535 || len(channels) != len(channelIDs) || len(channels[0]) == 0 {
		return nil, fmt.Errorf("grf2: invalid channel set")
	}
	frameSamples := search.FrameSamples(sampleRate)
	n := len(channels[0])
	frameCount := (n + frameSamples - 1) / frameSamples
	if frameCount <= 0 || frameCount > 65535 {
		return nil, fmt.Errorf("grf2: invalid frame count %d", frameCount)
	}
	for channel := range channels {
		if len(channels[channel]) != n {
			return nil, fmt.Errorf("grf2: channel %d length mismatch", channel)
		}
	}
	out := make([]byte, graphRiceFramedHeader, graphRiceFramedHeader+8+grrbHeaderSize(len(channels)))
	copy(out[:4], graphRiceFramedMagic)
	out[4] = bits
	binary.LittleEndian.PutUint16(out[6:8], uint16(frameCount))
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	binary.LittleEndian.PutUint32(out[8:12], rate)
	binary.LittleEndian.PutUint32(out[12:16], uint32(n))
	frameChannels := make([][]int32, len(channels))
	var encoder graphEncoder
	// Widen only one frame. The same backing array is reused across all frames.
	stride := 0
	if _, ok := any(channels).([][]int16); ok {
		stride = min(n, frameSamples)
	}
	buf := make([]int32, len(channels)*stride)
	for start := 0; start < n; start += frameSamples {
		end := min(start+frameSamples, n)
		for channel := range channels {
			frameChannels[channel] = pcmRow(channels[channel][start:end], buf[channel*stride:])
		}
		header := len(out)
		out = binary.LittleEndian.AppendUint32(out, uint32(end-start))
		out = binary.LittleEndian.AppendUint32(out, 0)
		var err error
		out, err = encoder.appendFrame(out, frameChannels, channelIDs, bits, sampleRate, search)
		if err != nil {
			return nil, err
		}
		binary.LittleEndian.PutUint32(out[header+4:], uint32(len(out)-header-8))
		if start == 0 && frameCount > 1 {
			// Use the observed frame size as a hint, bounded for outlier inputs.
			extra := int64(len(out)-header)*int64(frameCount-1) + 4
			out = slices.Grow(out, int(min(extra, 1<<20)))
		}
	}
	return binary.LittleEndian.AppendUint32(out, crc32.ChecksumIEEE(out)), nil
}

// Scratch is private to one decode. Output slices never alias the frame
// buffers, even if the same channel is requested more than once.
type graphScratch struct {
	header   GraphRiceHeader
	channels []graphChannel
}

type graphChannel struct {
	values []int32
	needed bool
}

var graphScratchPool = sync.Pool{New: func() any { return new(graphScratch) }}

func (s *graphScratch) release() {
	// Bound per-entry retention and drop all references to the input bundle,
	// including earlier, wider frames and partially parsed invalid frames.
	if cap(s.channels) > 256 {
		return
	}
	remaining := 65536
	for _, ch := range s.channels[:cap(s.channels)] {
		remaining -= cap(ch.values)
		if remaining < 0 {
			return
		}
	}
	clear(s.header.Payloads[:cap(s.header.Payloads)])
	graphScratchPool.Put(s)
}

func frameSlice[T any](buf []T, n int) []T {
	if cap(buf) < n {
		return make([]T, n)
	}
	return buf[:n]
}

func parseGraphRiceFrame(data []byte, buf GraphRiceHeader) (GraphRiceHeader, error) {
	return parseGraphFrame(data, buf, true)
}

func parseGraphFrame(data []byte, buf GraphRiceHeader, verify bool) (GraphRiceHeader, error) {
	if len(data) < grrbHeaderFixedSize+4 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: too short")
	}
	if string(data[:4]) != grrbMagic {
		return GraphRiceHeader{}, fmt.Errorf("grrb: bad magic")
	}
	paired := data[4] == graphPairVersion
	if data[4] != grrbVersion && !paired {
		return GraphRiceHeader{}, fmt.Errorf("grrb: unsupported version %d", data[4])
	}
	bits := data[5]
	nCh := int(binary.LittleEndian.Uint16(data[6:8]))
	if nCh < 2 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: invalid channel count %d", nCh)
	}
	hdrCRCOff := grrbHeaderFixedSize + nCh*grrbEntrySize
	hdrSize := hdrCRCOff + 4
	if len(data) < hdrSize+4 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: truncated header")
	}
	wantHdrCRC := binary.LittleEndian.Uint32(data[hdrCRCOff:hdrSize])
	if verify && crc32.ChecksumIEEE(data[:hdrCRCOff]) != wantHdrCRC {
		return GraphRiceHeader{}, fmt.Errorf("grrb: header CRC mismatch")
	}

	ids := frameSlice(buf.ChannelIDs, nCh)
	parents := frameSlice(buf.Parents, nCh)
	coefficients := frameSlice(buf.CoefficientsQ12, nCh)
	payloads := frameSlice(buf.Payloads, nCh)
	pairs := buf.Pairs[:0]
	deps := buf.dependencies[:0]
	hasPair := false
	if paired {
		pairs = frameSlice(pairs, nCh)
		clear(pairs)
		deps = frameSlice(deps, nCh)
	}
	for i := 0; i < nCh; i++ {
		entryOff := grrbHeaderFixedSize + i*grrbEntrySize
		ids[i] = binary.LittleEndian.Uint16(data[entryOff : entryOff+2])
		parents[i] = binary.LittleEndian.Uint16(data[entryOff+2 : entryOff+4])
		coefficients[i] = int32(binary.LittleEndian.Uint32(data[entryOff+12 : entryOff+16]))
		payloadOff := int(binary.LittleEndian.Uint32(data[entryOff+4 : entryOff+8]))
		payloadSize := int(binary.LittleEndian.Uint32(data[entryOff+8 : entryOff+12]))
		if parents[i] != grrbNoParent && int(parents[i]) >= i {
			return GraphRiceHeader{}, fmt.Errorf("grrb: invalid parent %d for channel %d", parents[i], i)
		}
		if paired {
			deps[i] = ownDependency(i)
			if parents[i] != grrbNoParent {
				deps[i] = deps[i].merge(deps[parents[i]])
			}
			second := int(uint32(payloadSize)>>16) - 1
			payloadSize &= math.MaxUint16
			if second >= 0 {
				p := GraphPair{int(parents[i]), second, int32(int16(coefficients[i])), coefficients[i] >> 16}
				if p.A >= i || p.B >= i || p.A == p.B || p.X == 0 || p.Y == 0 {
					return GraphRiceHeader{}, fmt.Errorf("grrb: invalid joint prediction for channel %d", i)
				}
				deps[i] = deps[i].merge(deps[second])
				pairs[i], coefficients[i] = p, p.X
				hasPair = true
			}
			if deps[i].count() > graphMaxDependencies {
				return GraphRiceHeader{}, fmt.Errorf("grrb: excessive prediction dependencies")
			}
		}
		if coefficients[i] < -graphCoeffLimit || coefficients[i] > graphCoeffLimit || (parents[i] == grrbNoParent) != (coefficients[i] == 0) {
			return GraphRiceHeader{}, fmt.Errorf("grrb: invalid prediction coefficient")
		}
		if payloadOff < hdrSize || payloadSize <= 0 || payloadSize > len(data)-4-payloadOff {
			return GraphRiceHeader{}, fmt.Errorf("grrb: invalid payload span for channel %d", i)
		}
		payloads[i] = data[payloadOff : payloadOff+payloadSize]
	}
	if paired && !hasPair {
		return GraphRiceHeader{}, fmt.Errorf("grrb: missing joint prediction")
	}
	wantBundleCRC := binary.LittleEndian.Uint32(data[len(data)-4:])
	if verify && crc32.ChecksumIEEE(data[:len(data)-4]) != wantBundleCRC {
		return GraphRiceHeader{}, fmt.Errorf("grrb: bundle CRC mismatch")
	}
	return GraphRiceHeader{
		BitsPerSample:   bits,
		ChannelIDs:      ids,
		Parents:         parents,
		CoefficientsQ12: coefficients,
		Pairs:           pairs,
		dependencies:    deps,
		SampleRate:      binary.LittleEndian.Uint32(data[8:12]),
		NumSamples:      binary.LittleEndian.Uint32(data[12:16]),
		Payloads:        payloads,
	}, nil
}

func DecodeGraphRiceInt16Channel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int16, error) {
	out, err := DecodeGraphRiceInt16Channels(bundle, []int{channelIndex}, sampleStart, sampleEnd)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func DecodeGraphRiceInt24Channel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	out, err := DecodeGraphRiceInt24Channels(bundle, []int{channelIndex}, sampleStart, sampleEnd)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func DecodeGraphRiceInt16Channels(bundle []byte, indices []int, start, end int) ([][]int16, error) {
	return DecodeGraphChannels[int16](bundle, indices, start, end, true)
}

func DecodeGraphRiceInt24Channels(bundle []byte, indices []int, start, end int) ([][]int32, error) {
	return DecodeGraphChannels[int32](bundle, indices, start, end, true)
}

// Parents always precede children, but each frame may use a different graph.
// Mark only the requested ancestry and reconstruct it in topological order.
func decodeGraphFrame[T int16 | int32](scratch *graphScratch, frame []byte, count int, indices []int, lo, hi int, out [][]T, total int, verify bool) error {
	h, err := parseGraphFrame(frame, scratch.header, verify)
	if err != nil {
		return err
	}
	if err := checkDepth[T](h.BitsPerSample); err != nil {
		return err
	}
	if int(h.NumSamples) != count {
		return fmt.Errorf("grf2: frame sample count mismatch")
	}
	scratch.header = h
	scratch.channels = frameSlice(scratch.channels, len(h.Payloads))
	channels := scratch.channels
	for i := range channels {
		channels[i].needed = false
	}
	for _, idx := range indices {
		if idx < 0 || idx >= len(channels) {
			return fmt.Errorf("grrb: channel index %d out of range", idx)
		}
		channels[idx].needed = true
	}
	for i := len(channels) - 1; i >= 0; i-- {
		if !channels[i].needed || h.Parents[i] == grrbNoParent {
			continue
		}
		channels[h.Parents[i]].needed = true
		if len(h.Pairs) > 0 && h.Pairs[i].Y != 0 {
			channels[h.Pairs[i].B].needed = true
		}
	}
	for i, ch := range channels {
		if !ch.needed {
			continue
		}
		v, err := rice.DecodeInt32RangeInto(ch.values, h.Payloads[i], count, lo, hi)
		if err != nil {
			return err
		}
		if len(h.Pairs) > 0 && h.Pairs[i].Y != 0 {
			p := h.Pairs[i]
			for j, x := range channels[p.A].values {
				v[j] += p.Predict(x, channels[p.B].values[j])
			}
		} else if parent := h.Parents[i]; parent != grrbNoParent {
			for j, x := range channels[parent].values {
				v[j] += GraphScaleSample(x, h.CoefficientsQ12[i])
			}
		}
		channels[i].values = v
	}
	for j, idx := range indices {
		if out[j] == nil {
			out[j] = make([]T, 0, total)
		}
		for _, v := range channels[idx].values {
			if int32(T(v)) != v {
				return fmt.Errorf("grf2: sample exceeds 16-bit range")
			}
			out[j] = append(out[j], T(v))
		}
	}
	return nil
}

func DecodeGraphChannels[T int16 | int32](bundle []byte, indices []int, sampleStart, sampleEnd int, verify bool) ([][]T, error) {
	if len(bundle) < 4 || string(bundle[:4]) != graphRiceFramedMagic {
		return nil, fmt.Errorf("graph rice: only GRF2 top-level bundles are supported")
	}
	if len(bundle) < graphRiceFramedHeader+4 {
		return nil, fmt.Errorf("grf2: invalid payload")
	}
	if verify && crc32.ChecksumIEEE(bundle[:len(bundle)-4]) != binary.LittleEndian.Uint32(bundle[len(bundle)-4:]) {
		return nil, fmt.Errorf("grf2: crc mismatch")
	}
	if err := checkDepth[T](bundle[4]); err != nil {
		return nil, err
	}
	frameCount := int(binary.LittleEndian.Uint16(bundle[6:8]))
	n := int(binary.LittleEndian.Uint32(bundle[12:16]))
	if frameCount <= 0 || n < frameCount || n > frameCount*2048 || sampleStart < 0 || sampleEnd > n || sampleStart > sampleEnd {
		return nil, fmt.Errorf("grf2: invalid range")
	}
	scratch := graphScratchPool.Get().(*graphScratch)
	defer scratch.release()
	out := make([][]T, len(indices))
	offset, position := graphRiceFramedHeader, 0
	for frame := 0; frame < frameCount; frame++ {
		if offset+8 > len(bundle)-4 {
			return nil, fmt.Errorf("grf2: truncated frame header")
		}
		count := int(binary.LittleEndian.Uint32(bundle[offset : offset+4]))
		size := int(binary.LittleEndian.Uint32(bundle[offset+4 : offset+8]))
		offset += 8
		if count <= 0 || count > 2048 || count > n-position || size <= 0 || size > len(bundle)-4-offset {
			return nil, fmt.Errorf("grf2: invalid frame")
		}
		frameEnd := position + count
		if frameEnd > sampleStart && position < sampleEnd {
			lo, hi := 0, count
			if sampleStart > position {
				lo = sampleStart - position
			}
			if sampleEnd < frameEnd {
				hi = sampleEnd - position
			}
			if err := decodeGraphFrame(scratch, bundle[offset:offset+size], count, indices, lo, hi, out, sampleEnd-sampleStart, verify); err != nil {
				return nil, err
			}
		}
		offset += size
		position = frameEnd
	}
	if position != n || offset != len(bundle)-4 {
		return nil, fmt.Errorf("grf2: frame/sample count mismatch")
	}
	return out, nil
}

// GraphScaleSample applies the wire Q12 coefficient with symmetric rounding.
func GraphScaleSample(v int32, coeff int32) int32 {
	product := int64(v) * int64(coeff)
	return roundGraphProduct(product)
}

// GraphFits returns the level-based Q12 slope and, for correlated archive
// channels, an optional first-difference slope insensitive to DC offsets.
// The encoder measures both with the same Rice budget and stores only one.
func GraphFits[T ~int16 | ~int32](src, parent []T, search GraphSearch) (int32, int32) {
	var xy, xx float64
	if search != ArchiveGraph || len(parent) < 3 {
		for i, x := range parent {
			xy += float64(src[i]) * float64(x)
			xx += float64(x) * float64(x)
		}
		return GraphCoefficient(xy, xx), 0
	}
	// Both fits use the same samples. Keep the last pair in registers and
	// accumulate level and difference correlations in a single pass.
	px, py := float64(parent[0]), float64(src[0])
	xy, xx = px*py, px*px
	var dx2, dy2, dxdy float64
	for i := 1; i < len(parent); i++ {
		x, y := float64(parent[i]), float64(src[i])
		dx, dy := x-px, y-py
		xy += x * y
		xx += x * x
		dx2 += dx * dx
		dy2 += dy * dy
		dxdy += dx * dy
		px, py = x, y
	}
	level := GraphCoefficient(xy, xx)
	if dxdy*dxdy <= .25*dx2*dy2 {
		return level, 0
	}
	diff := GraphCoefficient(dxdy, dx2)
	if diff == level || diff == GraphCoeffOne {
		return level, 0
	}
	return level, diff
}

// GraphCoefficient quantizes a zero-intercept slope from cross and parent energies.
func GraphCoefficient(xy, xx float64) int32 {
	if xx == 0 {
		return GraphCoeffOne
	}
	q := int64(math.Round((xy / xx) * float64(GraphCoeffOne)))
	if q > int64(graphCoeffLimit) {
		q = int64(graphCoeffLimit)
	}
	if q < -int64(graphCoeffLimit) {
		q = -int64(graphCoeffLimit)
	}
	return int32(q)
}

// Halfway cases round away from zero. Arithmetic shift rounds down, so add
// half a unit for positive products and one less for negative products.
func roundGraphProduct(product int64) int32 {
	return int32((product + 1<<(graphCoeffShift-1) + (product >> 63)) >> graphCoeffShift)
}
