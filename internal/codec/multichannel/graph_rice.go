package multichannel

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"

	"github.com/eegdb/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
)

const (
	grrbMagic           = "GRRB"
	grrbVersion         = 1
	grrbEntrySize       = 16
	grrbHeaderFixedSize = 16
	grrbNoParent        = int16(-1)
	graphCoeffShift     = 12
	graphCoeffOne       = int32(1 << graphCoeffShift)
	graphCoeffLimit     = int32(8 << graphCoeffShift)

	// graphRiceParentWindow：父通道只在前 K 路（外加通道 0）中搜索，复杂度 O(n·K)。
	graphRiceParentWindow = 8
	graphRiceFramedMagic  = "GRF2"
	graphRiceFramedHeader = 16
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

// EncodeGraphRiceInt16 encodes aligned int16 EEG channels using adaptive
// parent-channel residuals and predictive Rice payloads.
func EncodeGraphRiceInt16(channels [][]int16, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("grrb: channel data/id count mismatch")
	}
	int32Ch := make([][]int32, len(channels))
	for i, ch := range channels {
		int32Ch[i] = samplesToInt32(ch)
	}
	return encodeGraphRice(int32Ch, channelIDs, 16, sampleRate)
}

// EncodeGraphRiceInt24 encodes aligned int24 EEG channels.
func EncodeGraphRiceInt24(channels [][]int32, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	return encodeGraphRice(channels, channelIDs, 24, sampleRate)
}

func encodeGraphRice(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64) ([]byte, error) {
	return encodeGraphRiceFramed(channels, channelIDs, bits, sampleRate)
}

// encodeGraphRiceFrame encodes one GRF2 frame. GRRB is an internal frame
// representation, not an accepted top-level bundle format.
func encodeGraphRiceFrame(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64) ([]byte, error) {
	return encodeGraphRiceFrameModels(channels, channelIDs, bits, sampleRate, true)
}

func encodeGraphRiceFrameModels(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64, allowLPC bool) ([]byte, error) {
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

	var err error
	var encoder rice.Int32Encoder
	tryLPC := func(samples []int32, payload []byte) ([]byte, error) {
		if !allowLPC {
			return payload, nil
		}
		prepared, err := lpcrice.PrepareInt32(samples)
		if err != nil {
			return nil, err
		}
		if prepared.EncodedSize() < len(payload) {
			payload = prepared.Encode()
		}
		return payload, nil
	}
	payloads[0], err = encoder.EncodeIfSmaller(channels[0], 0)
	if err == nil {
		payloads[0], err = tryLPC(channels[0], payloads[0])
	}
	if err != nil {
		return nil, err
	}
	residual := make([]int32, n)
	for ch := 1; ch < nCh; ch++ {
		bestPayload, err := encoder.EncodeIfSmaller(channels[ch], 0)
		if err != nil {
			return nil, err
		}
		bestParent := grrbNoParent
		bestCoeff := int32(0)

		tryParent := func(parent int, coeff int32) error {
			src, ref := channels[ch], channels[parent]
			for i := 0; i < n; i++ {
				residual[i] = src[i] - graphScaleSample(ref[i], coeff)
			}
			payload, err := encoder.EncodeIfSmaller(residual, len(bestPayload))
			if err != nil {
				return err
			}
			if payload != nil {
				bestPayload = payload
				bestParent = int16(parent)
				bestCoeff = coeff
			}
			return nil
		}

		// Always try channel 0 as a global reference.
		tryParentCoefficients := func(parent int) error {
			coeff := graphFitCoefficient(channels[ch], channels[parent])
			if err := tryParent(parent, coeff); err != nil {
				return err
			}
			if coeff != graphCoeffOne {
				return tryParent(parent, graphCoeffOne)
			}
			return nil
		}
		if err := tryParentCoefficients(0); err != nil {
			return nil, err
		}
		// Bounded recent-window search (skip 0 if already tried).
		start := ch - graphRiceParentWindow
		if start < 1 {
			start = 1
		}
		for parent := start; parent < ch; parent++ {
			if err := tryParentCoefficients(parent); err != nil {
				return nil, err
			}
		}
		// Train LPC only on the Rice winner and the independent channel. Training
		// every rejected parent multiplies model search cost with little benefit.
		if bestParent != grrbNoParent {
			for i, v := range channels[ch] {
				residual[i] = v - graphScaleSample(channels[int(bestParent)][i], bestCoeff)
			}
			bestPayload, err = tryLPC(residual, bestPayload)
			if err != nil {
				return nil, err
			}
		}
		independent, err := tryLPC(channels[ch], bestPayload)
		if err != nil {
			return nil, err
		}
		if len(independent) < len(bestPayload) {
			bestPayload = independent
			bestParent = grrbNoParent
			bestCoeff = 0
		}
		payloads[ch] = bestPayload
		parents[ch] = bestParent
		coefficients[ch] = bestCoeff
	}

	hdrSize := grrbHeaderSize(nCh)
	if allowLPC {
		hdrSize = grrbHeaderFixedSize + 4
		for _, parent := range parents {
			hdrSize += 8
			if parent != grrbNoParent {
				hdrSize += 4
			}
		}
	}
	payloadStart := hdrSize
	total := hdrSize + 4 // bundle CRC
	for _, p := range payloads {
		total += len(p)
	}
	out := make([]byte, total)
	copy(out[0:4], grrbMagic)
	out[4] = grrbVersion
	if allowLPC {
		out[4] = 3
	}
	out[5] = bits
	binary.LittleEndian.PutUint16(out[6:8], uint16(nCh))
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	binary.LittleEndian.PutUint32(out[8:12], rate)
	binary.LittleEndian.PutUint32(out[12:16], uint32(n))

	pos := payloadStart
	entryOff := grrbHeaderFixedSize
	for i, id := range channelIDs {
		binary.LittleEndian.PutUint16(out[entryOff:entryOff+2], id)
		binary.LittleEndian.PutUint16(out[entryOff+2:entryOff+4], uint16(parents[i]))
		if allowLPC {
			binary.LittleEndian.PutUint32(out[entryOff+4:entryOff+8], uint32(len(payloads[i])))
			entryOff += 8
			if parents[i] != grrbNoParent {
				binary.LittleEndian.PutUint32(out[entryOff:entryOff+4], uint32(coefficients[i]))
				entryOff += 4
			}
		} else {
			binary.LittleEndian.PutUint32(out[entryOff+4:entryOff+8], uint32(pos))
			binary.LittleEndian.PutUint32(out[entryOff+8:entryOff+12], uint32(len(payloads[i])))
			binary.LittleEndian.PutUint32(out[entryOff+12:entryOff+16], uint32(coefficients[i]))
			entryOff += grrbEntrySize
		}
		copy(out[pos:], payloads[i])
		pos += len(payloads[i])
	}
	hdrCRCOff := hdrSize - 4
	binary.LittleEndian.PutUint32(out[hdrCRCOff:hdrCRCOff+4], crc32.ChecksumIEEE(out[:hdrCRCOff]))
	binary.LittleEndian.PutUint32(out[pos:pos+4], crc32.ChecksumIEEE(out[:pos]))
	return out, nil
}

// encodeGraphRiceFramed relearns the parent channel and Q12 coefficient for
// every time frame.
func encodeGraphRiceFramed(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64) ([]byte, error) {
	return encodeGraphRiceFramedModels(channels, channelIDs, bits, sampleRate, true)
}

func encodeGraphRiceFramedModels(channels [][]int32, channelIDs []uint16, bits uint8, sampleRate float64, allowLPC bool) ([]byte, error) {
	if len(channels) < 2 || len(channels) != len(channelIDs) || len(channels[0]) == 0 {
		return nil, fmt.Errorf("grf2: invalid channel set")
	}
	frameSamples := int(math.Round(sampleRate))
	if frameSamples < 256 {
		frameSamples = 256
	}
	if frameSamples > 2048 {
		frameSamples = 2048
	}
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
		payload, err := encodeGraphRiceFrameModels(frameChannels, channelIDs, bits, sampleRate, allowLPC)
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

func parseGraphRiceFrame(data []byte) (GraphRiceHeader, error) {
	if len(data) < grrbHeaderFixedSize+4 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: too short")
	}
	if string(data[:4]) != grrbMagic {
		return GraphRiceHeader{}, fmt.Errorf("grrb: bad magic")
	}
	if data[4] != grrbVersion && data[4] != 2 && data[4] != 3 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: unsupported version %d", data[4])
	}
	bits := data[5]
	nCh := int(binary.LittleEndian.Uint16(data[6:8]))
	if nCh < 2 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: invalid channel count %d", nCh)
	}
	hdrCRCOff := grrbHeaderFixedSize + nCh*grrbEntrySize
	compact := data[4] == 3
	if compact {
		hdrCRCOff = grrbHeaderFixedSize
		for i := 0; i < nCh; i++ {
			if hdrCRCOff+8 > len(data)-8 {
				return GraphRiceHeader{}, fmt.Errorf("grrb: truncated compact entry")
			}
			parent := int16(binary.LittleEndian.Uint16(data[hdrCRCOff+2 : hdrCRCOff+4]))
			hdrCRCOff += 8
			if parent != grrbNoParent {
				hdrCRCOff += 4
			}
		}
	}
	hdrSize := hdrCRCOff + 4
	if len(data) < hdrSize+4 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: truncated header")
	}
	wantHdrCRC := binary.LittleEndian.Uint32(data[hdrCRCOff:hdrSize])
	if crc32.ChecksumIEEE(data[:hdrCRCOff]) != wantHdrCRC {
		return GraphRiceHeader{}, fmt.Errorf("grrb: header CRC mismatch")
	}

	ids := make([]uint16, nCh)
	parents := make([]int16, nCh)
	coefficients := make([]int32, nCh)
	payloads := make([][]byte, nCh)
	entryOff, payloadPosition := grrbHeaderFixedSize, hdrSize
	for i := 0; i < nCh; i++ {
		ids[i] = binary.LittleEndian.Uint16(data[entryOff : entryOff+2])
		parents[i] = int16(binary.LittleEndian.Uint16(data[entryOff+2 : entryOff+4]))
		payloadOff, payloadSize := payloadPosition, 0
		if compact {
			payloadSize = int(binary.LittleEndian.Uint32(data[entryOff+4 : entryOff+8]))
			entryOff += 8
			if parents[i] != grrbNoParent {
				coefficients[i] = int32(binary.LittleEndian.Uint32(data[entryOff : entryOff+4]))
				entryOff += 4
			}
		} else {
			coefficients[i] = int32(binary.LittleEndian.Uint32(data[entryOff+12 : entryOff+16]))
			payloadOff = int(binary.LittleEndian.Uint32(data[entryOff+4 : entryOff+8]))
			payloadSize = int(binary.LittleEndian.Uint32(data[entryOff+8 : entryOff+12]))
			entryOff += grrbEntrySize
		}
		if parents[i] != grrbNoParent && (parents[i] < 0 || int(parents[i]) >= i) {
			return GraphRiceHeader{}, fmt.Errorf("grrb: invalid parent %d for channel %d", parents[i], i)
		}
		if payloadOff < hdrSize || payloadSize <= 0 || payloadOff+payloadSize > len(data)-4 {
			return GraphRiceHeader{}, fmt.Errorf("grrb: invalid payload span for channel %d", i)
		}
		payloads[i] = data[payloadOff : payloadOff+payloadSize]
		payloadPosition = payloadOff + payloadSize
	}
	if compact && payloadPosition != len(data)-4 {
		return GraphRiceHeader{}, fmt.Errorf("grrb: invalid compact payload length")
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
	raw, err := decodeGraphRiceChannel(bundle, channelIndex, sampleStart, sampleEnd)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(raw))
	for i, v := range raw {
		out[i] = int16(v)
	}
	return out, nil
}

func DecodeGraphRiceInt24Channel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	return decodeGraphRiceChannel(bundle, channelIndex, sampleStart, sampleEnd)
}

func decodeGraphRiceChannel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	if len(bundle) < 4 || string(bundle[:4]) != graphRiceFramedMagic {
		return nil, fmt.Errorf("graph rice: only GRF2 top-level bundles are supported")
	}
	return decodeGraphRiceFramedChannel(bundle, channelIndex, sampleStart, sampleEnd)
}

func decodeGraphRiceFrameChannel(bundle []byte, channelIndex int, sampleStart, sampleEnd int) ([]int32, error) {
	hdr, err := parseGraphRiceFrame(bundle)
	if err != nil {
		return nil, err
	}
	n := int(hdr.NumSamples)
	if channelIndex < 0 || channelIndex >= len(hdr.Payloads) {
		return nil, fmt.Errorf("grrb: channel index %d out of range", channelIndex)
	}
	if sampleStart < 0 {
		sampleStart = 0
	}
	if sampleEnd <= 0 || sampleEnd > n {
		sampleEnd = n
	}
	if sampleStart > sampleEnd {
		return nil, fmt.Errorf("grrb: invalid range [%d:%d)", sampleStart, sampleEnd)
	}

	memo := make(map[int][]int32)
	var decode func(int) ([]int32, error)
	decode = func(idx int) ([]int32, error) {
		if values, ok := memo[idx]; ok {
			return values, nil
		}
		var values []int32
		var err error
		p := hdr.Payloads[idx]
		if bundle[4] >= 2 && len(p) >= 4 && string(p[:4]) == "ELPC" {
			values, err = lpcrice.DecodeInt32Range(p, n, sampleStart, sampleEnd)
		} else {
			values, err = rice.DecodePredictiveRiceInt32Range(p, n, sampleStart, sampleEnd)
		}
		if err != nil {
			return nil, err
		}
		parent := hdr.Parents[idx]
		if parent != grrbNoParent {
			parentValues, err := decode(int(parent))
			if err != nil {
				return nil, err
			}
			for i := range values {
				values[i] += graphScaleSample(parentValues[i], hdr.CoefficientsQ12[idx])
			}
		}
		memo[idx] = values
		return values, nil
	}
	return decode(channelIndex)
}

func decodeGraphRiceFramedChannel(bundle []byte, channelIndex, sampleStart, sampleEnd int) ([]int32, error) {
	if len(bundle) < graphRiceFramedHeader+4 || string(bundle[:4]) != graphRiceFramedMagic {
		return nil, fmt.Errorf("grf2: invalid payload")
	}
	if crc32.ChecksumIEEE(bundle[:len(bundle)-4]) != binary.LittleEndian.Uint32(bundle[len(bundle)-4:]) {
		return nil, fmt.Errorf("grf2: crc mismatch")
	}
	frameCount := int(binary.LittleEndian.Uint16(bundle[6:8]))
	n := int(binary.LittleEndian.Uint32(bundle[12:16]))
	if frameCount <= 0 || sampleStart < 0 || sampleEnd > n || sampleStart > sampleEnd {
		return nil, fmt.Errorf("grf2: invalid range")
	}
	out := make([]int32, 0, sampleEnd-sampleStart)
	offset, position := graphRiceFramedHeader, 0
	for frame := 0; frame < frameCount; frame++ {
		if offset+8 > len(bundle)-4 {
			return nil, fmt.Errorf("grf2: truncated frame header")
		}
		count := int(binary.LittleEndian.Uint32(bundle[offset : offset+4]))
		size := int(binary.LittleEndian.Uint32(bundle[offset+4 : offset+8]))
		offset += 8
		if count <= 0 || size <= 0 || offset+size > len(bundle)-4 {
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
			values, err := decodeGraphRiceFrameChannel(bundle[offset:offset+size], channelIndex, lo, hi)
			if err != nil {
				return nil, err
			}
			out = append(out, values...)
		}
		offset += size
		position = frameEnd
	}
	if position != n || offset != len(bundle)-4 || len(out) != sampleEnd-sampleStart {
		return nil, fmt.Errorf("grf2: frame/sample count mismatch")
	}
	return out, nil
}

func graphScaleSample(v int32, coeff int32) int32 {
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
	if xx == 0 {
		return graphCoeffOne
	}
	q := int64(math.Round((xy / xx) * float64(graphCoeffOne)))
	if q > int64(graphCoeffLimit) {
		q = int64(graphCoeffLimit)
	}
	if q < -int64(graphCoeffLimit) {
		q = -int64(graphCoeffLimit)
	}
	return int32(q)
}
