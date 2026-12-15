package multichannel

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"sync"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
)

const (
	grrbMagic           = "GRRB"
	grrbVersion         = 1
	grrbEntrySize       = 16
	grrbHeaderFixedSize = 16
	grrbNoParent        = int16(-1)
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
	Parent    int16
	Offset    uint32
	Size      uint32
	CoeffQ12  int32
}

// GraphRiceHeader describes a parsed adaptive graph-residual Rice bundle.
type GraphRiceHeader struct {
	BitsPerSample   uint8
	ChannelIDs      []uint16
	Parents         []int16
	CoefficientsQ12 []int32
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

// graphScore compares the total transition error in each polarity. The same
// polarity must hold across the probe. At most 96 signed 32-bit differences
// of differences fit comfortably into the uint64 accumulators.
func graphScore[T ~int16 | ~int32](values, reference []T, search GraphSearch) uint64 {
	if len(values) < 2 || len(values) != len(reference) {
		return math.MaxUint64
	}
	transitions := min(len(values)-1, graphRiceProbeTransitions)
	var direct, inverse uint64
	for sample := 0; sample < transitions; sample++ {
		i := 1 + sample*(len(values)-2)/max(1, transitions-1)
		x := int64(values[i]) - int64(values[i-1])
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
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("grrb: channel data/id count mismatch")
	}
	int32Ch := make([][]int32, len(channels))
	for i, ch := range channels {
		int32Ch[i] = samplesToInt32(ch)
	}
	return encodeGraphRiceFramed(int32Ch, channelIDs, 16, sampleRate, search)
}

// EncodeGraphRiceInt24 encodes aligned int24 EEG channels.
func EncodeGraphRiceInt24(channels [][]int32, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	return encodeGraphRiceFramed(channels, channelIDs, 24, sampleRate, StandardGraph)
}

// encodeGraphRiceFrame encodes one GRF2 frame. GRRB is an internal frame
// representation, not an accepted top-level bundle format.
func encodeGraphRiceFrame(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64, search GraphSearch) ([]byte, error) {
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

	payloads := make([][]byte, nCh)
	parents := make([]int16, nCh)
	coefficients := make([]int32, nCh)
	for ch := range parents {
		parents[ch] = grrbNoParent
	}

	var cost rice.Competition
	residual, winner := make([]int32, n), make([]int32, n)
	for ch := 0; ch < nCh; ch++ {
		cost.Reset()
		if _, err := cost.Consider(channels[ch]); err != nil {
			return nil, err
		}
		bestSamples := channels[ch]
		bestParent := grrbNoParent
		bestCoeff := int32(0)

		tryParent := func(parent int, coeff int32) error {
			src, ref := channels[ch], channels[parent]
			for i := 0; i < n; i++ {
				residual[i] = src[i] - GraphScaleSample(ref[i], coeff)
			}
			improved, err := cost.Consider(residual)
			if err != nil {
				return err
			}
			if improved {
				winner, residual = residual, winner
				bestSamples = winner
				bestParent = int16(parent)
				bestCoeff = coeff
			}
			return nil
		}

		// Always try channel 0 as a global reference.
		tryParentCoefficients := func(parent int) error {
			coeff := graphFitCoefficient(channels[ch], channels[parent])
			// A zero coefficient exactly duplicates the independent trial.
			if coeff == 0 {
				return tryParent(parent, GraphCoeffOne)
			}
			if err := tryParent(parent, coeff); err != nil {
				return err
			}
			if coeff != GraphCoeffOne {
				return tryParent(parent, GraphCoeffOne)
			}
			return nil
		}
		if ch == 0 {
			payloads[ch] = cost.Encode(bestSamples)
			continue
		}
		if err := tryParentCoefficients(0); err != nil {
			return nil, err
		}
		// Use a cheap transition-residual probe to shortlist the recent window,
		// then pay the full Rice cost only for the strongest candidates.
		for _, parent := range GraphParents(channels, ch, search) {
			if parent < 0 {
				continue
			}
			if err := tryParentCoefficients(parent); err != nil {
				return nil, err
			}
		}
		payloads[ch] = cost.Encode(bestSamples)
		parents[ch] = bestParent
		coefficients[ch] = bestCoeff
	}

	hdrSize := grrbHeaderSize(nCh)
	payloadStart := hdrSize
	total := hdrSize + 4 // bundle CRC
	for _, p := range payloads {
		total += len(p)
	}
	out := make([]byte, total)
	copy(out[0:4], grrbMagic)
	out[4] = grrbVersion
	out[5] = bits
	binary.LittleEndian.PutUint16(out[6:8], uint16(nCh))
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	binary.LittleEndian.PutUint32(out[8:12], rate)
	binary.LittleEndian.PutUint32(out[12:16], uint32(n))

	pos := payloadStart
	for i, id := range channelIDs {
		entryOff := grrbHeaderFixedSize + i*grrbEntrySize
		binary.LittleEndian.PutUint16(out[entryOff:entryOff+2], id)
		binary.LittleEndian.PutUint16(out[entryOff+2:entryOff+4], uint16(parents[i]))
		binary.LittleEndian.PutUint32(out[entryOff+4:entryOff+8], uint32(pos))
		binary.LittleEndian.PutUint32(out[entryOff+8:entryOff+12], uint32(len(payloads[i])))
		binary.LittleEndian.PutUint32(out[entryOff+12:entryOff+16], uint32(coefficients[i]))
		copy(out[pos:], payloads[i])
		pos += len(payloads[i])
	}
	hdrCRCOff := grrbHeaderFixedSize + nCh*grrbEntrySize
	binary.LittleEndian.PutUint32(out[hdrCRCOff:hdrCRCOff+4], crc32.ChecksumIEEE(out[:hdrCRCOff]))
	binary.LittleEndian.PutUint32(out[pos:pos+4], crc32.ChecksumIEEE(out[:pos]))
	return out, nil
}

// GraphParents shortlists two preceding channels for both estimation and encoding.
// Channel zero is always evaluated separately as the global reference.
func GraphParents[T ~int16 | ~int32](channels [][]T, end int, search GraphSearch) [graphRiceExactParents]int {
	values := channels[end]
	first := max(1, end-search.parentWindow())
	selected := [graphRiceExactParents]int{-1, -1}
	scores := [graphRiceExactParents]uint64{math.MaxUint64, math.MaxUint64}
	for parent := first; parent < end; parent++ {
		if len(channels[parent]) != len(values) {
			continue
		}
		score := graphScore(values, channels[parent], search)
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
func encodeGraphRiceFramed(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64, search GraphSearch) ([]byte, error) {
	if len(channels) < 2 || len(channels) != len(channelIDs) || len(channels[0]) == 0 {
		return nil, fmt.Errorf("grf2: invalid channel set")
	}
	frameSamples := search.FrameSamples(sampleRate)
	n := len(channels[0])
	frameCount := (n + frameSamples - 1) / frameSamples
	if frameCount <= 0 || frameCount > 65535 {
		return nil, fmt.Errorf("grf2: invalid frame count %d", frameCount)
	}
	out := make([]byte, graphRiceFramedHeader)
	copy(out[:4], graphRiceFramedMagic)
	out[4] = bits
	binary.LittleEndian.PutUint16(out[6:8], uint16(frameCount))
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	binary.LittleEndian.PutUint32(out[8:12], rate)
	binary.LittleEndian.PutUint32(out[12:16], uint32(n))
	for start := 0; start < n; start += frameSamples {
		end := start + frameSamples
		if end > n {
			end = n
		}
		frameChannels := make([][]int32, len(channels))
		for channel := range channels {
			if len(channels[channel]) != n {
				return nil, fmt.Errorf("grf2: channel %d length mismatch", channel)
			}
			frameChannels[channel] = channels[channel][start:end]
		}
		payload, err := encodeGraphRiceFrame(frameChannels, channelIDs, bits, sampleRate, search)
		if err != nil {
			return nil, err
		}
		header := make([]byte, 8)
		binary.LittleEndian.PutUint32(header[:4], uint32(end-start))
		binary.LittleEndian.PutUint32(header[4:8], uint32(len(payload)))
		out = append(out, header...)
		out = append(out, payload...)
	}
	crc := make([]byte, 4)
	binary.LittleEndian.PutUint32(crc, crc32.ChecksumIEEE(out))
	return append(out, crc...), nil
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
	if len(data) < grrbHeaderFixedSize+4 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: too short")
	}
	if string(data[:4]) != grrbMagic {
		return GraphRiceHeader{}, fmt.Errorf("grrb: bad magic")
	}
	if data[4] != grrbVersion {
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
	if crc32.ChecksumIEEE(data[:hdrCRCOff]) != wantHdrCRC {
		return GraphRiceHeader{}, fmt.Errorf("grrb: header CRC mismatch")
	}

	ids := frameSlice(buf.ChannelIDs, nCh)
	parents := frameSlice(buf.Parents, nCh)
	coefficients := frameSlice(buf.CoefficientsQ12, nCh)
	payloads := frameSlice(buf.Payloads, nCh)
	for i := 0; i < nCh; i++ {
		entryOff := grrbHeaderFixedSize + i*grrbEntrySize
		ids[i] = binary.LittleEndian.Uint16(data[entryOff : entryOff+2])
		parents[i] = int16(binary.LittleEndian.Uint16(data[entryOff+2 : entryOff+4]))
		coefficients[i] = int32(binary.LittleEndian.Uint32(data[entryOff+12 : entryOff+16]))
		payloadOff := int(binary.LittleEndian.Uint32(data[entryOff+4 : entryOff+8]))
		payloadSize := int(binary.LittleEndian.Uint32(data[entryOff+8 : entryOff+12]))
		if parents[i] != grrbNoParent && (parents[i] < 0 || int(parents[i]) >= i) {
			return GraphRiceHeader{}, fmt.Errorf("grrb: invalid parent %d for channel %d", parents[i], i)
		}
		if payloadOff < hdrSize || payloadSize <= 0 || payloadSize > len(data)-4-payloadOff {
			return GraphRiceHeader{}, fmt.Errorf("grrb: invalid payload span for channel %d", i)
		}
		payloads[i] = data[payloadOff : payloadOff+payloadSize]
	}
	wantBundleCRC := binary.LittleEndian.Uint32(data[len(data)-4:])
	if crc32.ChecksumIEEE(data[:len(data)-4]) != wantBundleCRC {
		return GraphRiceHeader{}, fmt.Errorf("grrb: bundle CRC mismatch")
	}
	return GraphRiceHeader{
		BitsPerSample:   bits,
		ChannelIDs:      ids,
		Parents:         parents,
		CoefficientsQ12: coefficients,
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
	return decodeGraphChannels[int16](bundle, indices, start, end)
}

func DecodeGraphRiceInt24Channels(bundle []byte, indices []int, start, end int) ([][]int32, error) {
	return decodeGraphChannels[int32](bundle, indices, start, end)
}

// Parents always precede children, but each frame may use a different graph.
// Mark only the requested ancestry and reconstruct it in topological order.
func decodeGraphFrame[T int16 | int32](scratch *graphScratch, frame []byte, count int, indices []int, lo, hi int, out [][]T, total int) error {
	h, err := parseGraphRiceFrame(frame, scratch.header)
	if err != nil {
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
		for i := idx; i >= 0 && !channels[i].needed; i = int(h.Parents[i]) {
			channels[i].needed = true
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
		if parent := h.Parents[i]; parent != grrbNoParent {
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
			out[j] = append(out[j], T(v))
		}
	}
	return nil
}

func decodeGraphChannels[T int16 | int32](bundle []byte, indices []int, sampleStart, sampleEnd int) ([][]T, error) {
	if len(bundle) < 4 || string(bundle[:4]) != graphRiceFramedMagic {
		return nil, fmt.Errorf("graph rice: only GRF2 top-level bundles are supported")
	}
	if len(bundle) < graphRiceFramedHeader+4 {
		return nil, fmt.Errorf("grf2: invalid payload")
	}
	if crc32.ChecksumIEEE(bundle[:len(bundle)-4]) != binary.LittleEndian.Uint32(bundle[len(bundle)-4:]) {
		return nil, fmt.Errorf("grf2: crc mismatch")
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
			if err := decodeGraphFrame(scratch, bundle[offset:offset+size], count, indices, lo, hi, out, sampleEnd-sampleStart); err != nil {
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
	if product < 0 {
		return -int32((-product + 1<<(graphCoeffShift-1)) >> graphCoeffShift)
	}
	return int32((product + 1<<(graphCoeffShift-1)) >> graphCoeffShift)
}

// graphFitCoefficient computes a bounded, zero-intercept least-squares slope.
// float64 is used only by the encoder; decoding remains deterministic integer math.
func graphFitCoefficient(src, parent []int32) int32 {
	var xy, xx float64
	for i, x := range parent {
		xy += float64(src[i]) * float64(x)
		xx += float64(x) * float64(x)
	}
	return GraphCoefficient(xy, xx)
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
