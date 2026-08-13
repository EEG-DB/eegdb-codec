package codec

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"runtime"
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
	graphCoeffOne       = int32(1 << graphCoeffShift)
	graphCoeffLimit     = int32(8 << graphCoeffShift)

	// graphRiceParentWindow：父通道只在前 K 路（外加通道 0）中搜索，复杂度 O(n·K)。
	graphRiceParentWindow = 8
	// Bound per-bundle parallelism so concurrent imports do not create a
	// goroutine burst on high-core servers.
	graphRiceMaxWorkers = 8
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
	payloads[0], err = rice.EncodePredictiveRiceInt32(channels[0])
	if err != nil {
		return nil, err
	}
	errs := make([]error, nCh)
	encodeChannel := func(ch int) {
		payloads[ch], parents[ch], coefficients[ch], errs[ch] = encodeGraphRiceChannel(channels, ch)
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > graphRiceMaxWorkers {
		workers = graphRiceMaxWorkers
	}
	if workers > nCh-1 {
		workers = nCh - 1
	}
	if workers <= 1 || nCh < 4 {
		for ch := 1; ch < nCh; ch++ {
			encodeChannel(ch)
		}
	} else {
		jobs := make(chan int)
		var wg sync.WaitGroup
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer wg.Done()
				for ch := range jobs {
					encodeChannel(ch)
				}
			}()
		}
		for ch := 1; ch < nCh; ch++ {
			jobs <- ch
		}
		close(jobs)
		wg.Wait()
	}
	for ch := 1; ch < nCh; ch++ {
		if errs[ch] != nil {
			return nil, errs[ch]
		}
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

func encodeGraphRiceChannel(channels [][]int32, ch int) ([]byte, int16, int32, error) {
	n := len(channels[ch])
	residual := make([]int32, n)
	bestSize, err := rice.PredictiveRiceEncodedSizeInt32(channels[ch])
	if err != nil {
		return nil, grrbNoParent, 0, err
	}
	bestParent := grrbNoParent
	bestCoeff := int32(0)

	tryParent := func(parent int, coeff int32) error {
		src, ref := channels[ch], channels[parent]
		for i := 0; i < n; i++ {
			residual[i] = src[i] - graphScaleSample(ref[i], coeff)
		}
		size, err := rice.PredictiveRiceEncodedSizeInt32(residual)
		if err != nil {
			return err
		}
		if size < bestSize {
			bestSize = size
			bestParent = int16(parent)
			bestCoeff = coeff
		}
		return nil
	}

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
		return nil, grrbNoParent, 0, err
	}
	start := ch - graphRiceParentWindow
	if start < 1 {
		start = 1
	}
	for parent := start; parent < ch; parent++ {
		if err := tryParentCoefficients(parent); err != nil {
			return nil, grrbNoParent, 0, err
		}
	}

	toEncode := channels[ch]
	if bestParent != grrbNoParent {
		ref := channels[int(bestParent)]
		for i := 0; i < n; i++ {
			residual[i] = channels[ch][i] - graphScaleSample(ref[i], bestCoeff)
		}
		toEncode = residual
	}
	payload, err := rice.EncodePredictiveRiceInt32(toEncode)
	if err != nil {
		return nil, grrbNoParent, 0, err
	}
	if len(payload) != bestSize {
		return nil, grrbNoParent, 0, fmt.Errorf("grrb: estimated payload size %d != encoded size %d", bestSize, len(payload))
	}
	return payload, bestParent, bestCoeff, nil
}

// ParseGraphRice parses and validates a graph-residual Rice bundle.
func ParseGraphRice(data []byte) (GraphRiceHeader, error) {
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

	ids := make([]uint16, nCh)
	parents := make([]int16, nCh)
	coefficients := make([]int32, nCh)
	payloads := make([][]byte, nCh)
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
		if payloadOff < hdrSize || payloadSize <= 0 || payloadOff+payloadSize > len(data)-4 {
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
	hdr, err := ParseGraphRice(bundle)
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
		values, err := rice.DecodePredictiveRiceInt32Range(hdr.Payloads[idx], n, sampleStart, sampleEnd)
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
