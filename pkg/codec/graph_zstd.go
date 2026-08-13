package codec

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"math/bits"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/segment"
	"github.com/klauspost/compress/zstd"
)

const (
	graphZstdMagic        = "GZRB"
	graphZstdVersion      = 1
	graphZstdFixedHeader  = 24
	graphZstdChannelSize  = 8
	graphZstdSegmentSize  = 12
	graphZstdDictionaryID = 0x475a5242
	graphZstdSegmentScale = 4
)

type graphZstdSegment struct {
	count  uint32
	offset uint32
	size   uint32
}

// GraphZstdHeader describes a segmented graph-residual Zstd bundle.
type GraphZstdHeader struct {
	BitsPerSample   uint8
	ChannelIDs      []uint16
	Parents         []int16
	CoefficientsQ12 []int32
	SampleRate      uint32
	NumSamples      uint32
	SegmentSamples  uint32
	Segments        []graphZstdSegment
	data            []byte
}

func EncodeGraphZstdInt16(channels [][]int16, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	values := make([][]int32, len(channels))
	for ch := range channels {
		values[ch] = make([]int32, len(channels[ch]))
		for i, v := range channels[ch] {
			values[ch][i] = int32(v)
		}
	}
	return encodeGraphZstd(values, channelIDs, 16, sampleRate)
}

func EncodeGraphZstdInt24(channels [][]int32, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	return encodeGraphZstd(channels, channelIDs, 24, sampleRate)
}

func encodeGraphZstd(channels [][]int32, channelIDs []uint16, sampleBits uint8, sampleRate float64) ([]byte, error) {
	if len(channels) != len(channelIDs) || len(channels) < 2 || len(channels) > 65535 {
		return nil, fmt.Errorf("gzrb: invalid channel data/id count")
	}
	n, nCh := len(channels[0]), len(channels)
	if n == 0 {
		return nil, fmt.Errorf("gzrb: empty samples")
	}
	for ch := range channels {
		if len(channels[ch]) != n {
			return nil, fmt.Errorf("gzrb: channel %d length mismatch", ch)
		}
	}
	graphParents, graphCoefficients := chooseGraphZstdParents(channels, sampleBits)
	noParents, noCoefficients := make([]int16, nCh), make([]int32, nCh)
	for ch := range noParents {
		noParents[ch] = grrbNoParent
	}
	graphBundle, err := encodeGraphZstdBundle(channels, channelIDs, sampleBits, sampleRate, graphParents, graphCoefficients)
	if err != nil {
		return nil, err
	}
	temporalBundle, err := encodeGraphZstdBundle(channels, channelIDs, sampleBits, sampleRate, noParents, noCoefficients)
	if err != nil {
		return nil, err
	}
	if len(temporalBundle) < len(graphBundle) {
		return temporalBundle, nil
	}
	return graphBundle, nil
}

func encodeGraphZstdBundle(channels [][]int32, channelIDs []uint16, sampleBits uint8, sampleRate float64, parents []int16, coefficients []int32) ([]byte, error) {
	n, nCh := len(channels[0]), len(channels)
	segmentSamples := segment.SamplesForRate(sampleRate) * graphZstdSegmentScale
	if segmentSamples < 2 {
		segmentSamples = 2
	}
	if segmentSamples > n {
		segmentSamples = n
	}
	segmentCount := (n + segmentSamples - 1) / segmentSamples
	headerSize := graphZstdFixedHeader + nCh*graphZstdChannelSize + segmentCount*graphZstdSegmentSize + 4
	out := make([]byte, headerSize)
	copy(out[:4], graphZstdMagic)
	out[4], out[5] = graphZstdVersion, sampleBits
	binary.LittleEndian.PutUint16(out[6:8], uint16(nCh))
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	binary.LittleEndian.PutUint32(out[8:12], rate)
	binary.LittleEndian.PutUint32(out[12:16], uint32(n))
	binary.LittleEndian.PutUint32(out[16:20], uint32(segmentSamples))
	binary.LittleEndian.PutUint32(out[20:24], uint32(segmentCount))
	for ch := 0; ch < nCh; ch++ {
		off := graphZstdFixedHeader + ch*graphZstdChannelSize
		binary.LittleEndian.PutUint16(out[off:off+2], channelIDs[ch])
		binary.LittleEndian.PutUint16(out[off+2:off+4], uint16(parents[ch]))
		binary.LittleEndian.PutUint32(out[off+4:off+8], uint32(coefficients[ch]))
	}
	segmentTable := graphZstdFixedHeader + nCh*graphZstdChannelSize
	var dictionary []byte
	var dictEncoder *zstd.Encoder
	defer func() {
		if dictEncoder != nil {
			dictEncoder.Close()
		}
	}()
	for segIndex, start := 0, 0; start < n; segIndex, start = segIndex+1, start+segmentSamples {
		end := start + segmentSamples
		if end > n {
			end = n
		}
		raw := encodeGraphZstdSegment(channels, parents, coefficients, sampleBits, start, end)
		var compressed []byte
		if dictionary == nil {
			dictionary = append([]byte(nil), raw...)
			compressed = block.CompressZstdRaw(raw)
			if segmentCount > 1 {
				var err error
				dictEncoder, err = zstd.NewWriter(nil,
					zstd.WithEncoderLevel(zstd.SpeedBetterCompression),
					zstd.WithEncoderConcurrency(1),
					zstd.WithLowerEncoderMem(true),
					zstd.WithEncoderDictRaw(graphZstdDictionaryID, dictionary))
				if err != nil {
					return nil, fmt.Errorf("gzrb: dictionary encoder: %w", err)
				}
			}
		} else {
			compressed = dictEncoder.EncodeAll(raw, nil)
		}
		entry := segmentTable + segIndex*graphZstdSegmentSize
		binary.LittleEndian.PutUint32(out[entry:entry+4], uint32(end-start))
		binary.LittleEndian.PutUint32(out[entry+4:entry+8], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[entry+8:entry+12], uint32(len(compressed)))
		out = append(out, compressed...)
	}
	headerCRCOff := headerSize - 4
	binary.LittleEndian.PutUint32(out[headerCRCOff:headerSize], crc32.ChecksumIEEE(out[:headerCRCOff]))
	var bundleCRC [4]byte
	binary.LittleEndian.PutUint32(bundleCRC[:], crc32.ChecksumIEEE(out))
	out = append(out, bundleCRC[:]...)
	return out, nil
}

func chooseGraphZstdParents(channels [][]int32, sampleBits uint8) ([]int16, []int32) {
	parents := make([]int16, len(channels))
	coefficients := make([]int32, len(channels))
	for ch := range parents {
		parents[ch] = grrbNoParent
	}
	for ch := 1; ch < len(channels); ch++ {
		bestScore := graphTemporalScore(channels[ch], nil, 0, sampleBits)
		start := ch - graphRiceParentWindow
		if start < 1 {
			start = 1
		}
		candidates := []int{0}
		for parent := start; parent < ch; parent++ {
			candidates = append(candidates, parent)
		}
		for _, parent := range candidates {
			coeff := graphFitCoefficient(channels[ch], channels[parent])
			for _, candidateCoeff := range []int32{coeff, graphCoeffOne} {
				score := graphTemporalScore(channels[ch], channels[parent], candidateCoeff, sampleBits)
				if score < bestScore {
					bestScore = score
					parents[ch] = int16(parent)
					coefficients[ch] = candidateCoeff
				}
				if coeff == graphCoeffOne {
					break
				}
			}
		}
	}
	return parents, coefficients
}

func graphTemporalScore(src, parent []int32, coeff int32, sampleBits uint8) uint64 {
	var score uint64
	var prev1, prev2 uint32
	for i, value := range src {
		spatial := uint32(value)
		if parent != nil {
			spatial -= uint32(graphScaleSample(parent[i], coeff))
		}
		if sampleBits == 16 {
			spatial &= 0xffff
		}
		residual := spatial
		if i >= 2 {
			residual -= 2*prev1 - prev2
		}
		signed := int64(signSample(residual, sampleBits))
		zigzag := uint64(signed<<1) ^ uint64(signed>>63)
		score += uint64(bits.Len64(zigzag))
		prev2, prev1 = prev1, spatial
	}
	return score
}

func encodeGraphZstdSegment(channels [][]int32, parents []int16, coefficients []int32, sampleBits uint8, start, end int) []byte {
	nCh := len(channels)
	bytesPerSample := int(sampleBits+7) / 8
	out := make([]byte, 0, (end-start)*nCh*bytesPerSample)
	for ch := 0; ch < nCh; ch++ {
		var prev1, prev2 uint32
		for i := start; i < end; i++ {
			local := i - start
			spatial := uint32(channels[ch][i])
			if parents[ch] != grrbNoParent {
				spatial -= uint32(graphScaleSample(channels[int(parents[ch])][i], coefficients[ch]))
			}
			if sampleBits == 16 {
				spatial &= 0xffff
			} else {
				spatial &= 0xffffff
			}
			residual := spatial
			if local >= 2 {
				residual -= 2*prev1 - prev2
			}
			if sampleBits == 16 {
				out = binary.LittleEndian.AppendUint16(out, uint16(residual))
			} else {
				out = append(out, byte(residual), byte(residual>>8), byte(residual>>16))
			}
			prev2, prev1 = prev1, spatial
		}
	}
	return out
}

func ParseGraphZstd(data []byte) (GraphZstdHeader, error) {
	if len(data) < graphZstdFixedHeader+4+4 || string(data[:4]) != graphZstdMagic || data[4] != graphZstdVersion {
		return GraphZstdHeader{}, fmt.Errorf("gzrb: invalid header")
	}
	sampleBits := data[5]
	if sampleBits != 16 && sampleBits != 24 {
		return GraphZstdHeader{}, fmt.Errorf("gzrb: invalid sample width %d", sampleBits)
	}
	nCh := int(binary.LittleEndian.Uint16(data[6:8]))
	nSamples := binary.LittleEndian.Uint32(data[12:16])
	segmentSamples := binary.LittleEndian.Uint32(data[16:20])
	nSegments := int(binary.LittleEndian.Uint32(data[20:24]))
	if nCh < 2 || nSamples == 0 || segmentSamples < 2 || nSegments <= 0 || nSegments > int(nSamples) {
		return GraphZstdHeader{}, fmt.Errorf("gzrb: invalid dimensions")
	}
	headerSize := graphZstdFixedHeader + nCh*graphZstdChannelSize + nSegments*graphZstdSegmentSize + 4
	if headerSize > len(data)-4 {
		return GraphZstdHeader{}, fmt.Errorf("gzrb: truncated header")
	}
	headerCRCOff := headerSize - 4
	if crc32.ChecksumIEEE(data[:headerCRCOff]) != binary.LittleEndian.Uint32(data[headerCRCOff:headerSize]) {
		return GraphZstdHeader{}, fmt.Errorf("gzrb: header CRC mismatch")
	}
	if crc32.ChecksumIEEE(data[:len(data)-4]) != binary.LittleEndian.Uint32(data[len(data)-4:]) {
		return GraphZstdHeader{}, fmt.Errorf("gzrb: bundle CRC mismatch")
	}
	h := GraphZstdHeader{
		BitsPerSample: sampleBits, SampleRate: binary.LittleEndian.Uint32(data[8:12]), NumSamples: nSamples,
		SegmentSamples: segmentSamples, ChannelIDs: make([]uint16, nCh), Parents: make([]int16, nCh),
		CoefficientsQ12: make([]int32, nCh), Segments: make([]graphZstdSegment, nSegments), data: data,
	}
	for ch := 0; ch < nCh; ch++ {
		off := graphZstdFixedHeader + ch*graphZstdChannelSize
		h.ChannelIDs[ch] = binary.LittleEndian.Uint16(data[off : off+2])
		h.Parents[ch] = int16(binary.LittleEndian.Uint16(data[off+2 : off+4]))
		h.CoefficientsQ12[ch] = int32(binary.LittleEndian.Uint32(data[off+4 : off+8]))
		if ch == 0 && h.Parents[ch] != grrbNoParent || ch > 0 && (h.Parents[ch] < grrbNoParent || h.Parents[ch] >= int16(ch)) {
			return GraphZstdHeader{}, fmt.Errorf("gzrb: invalid parent %d for channel %d", h.Parents[ch], ch)
		}
	}
	table := graphZstdFixedHeader + nCh*graphZstdChannelSize
	totalSamples := uint64(0)
	expectedOffset := uint32(headerSize)
	for i := 0; i < nSegments; i++ {
		off := table + i*graphZstdSegmentSize
		s := graphZstdSegment{count: binary.LittleEndian.Uint32(data[off : off+4]), offset: binary.LittleEndian.Uint32(data[off+4 : off+8]), size: binary.LittleEndian.Uint32(data[off+8 : off+12])}
		if s.count == 0 || s.count > segmentSamples || s.size == 0 || s.offset != expectedOffset || uint64(s.offset)+uint64(s.size) > uint64(len(data)-4) {
			return GraphZstdHeader{}, fmt.Errorf("gzrb: invalid segment %d", i)
		}
		totalSamples += uint64(s.count)
		expectedOffset += s.size
		h.Segments[i] = s
	}
	if totalSamples != uint64(nSamples) || expectedOffset != uint32(len(data)-4) {
		return GraphZstdHeader{}, fmt.Errorf("gzrb: sample count mismatch")
	}
	return h, nil
}

func DecodeGraphZstdInt16Channel(bundle []byte, channelIndex, start, end int) ([]int16, error) {
	values, err := decodeGraphZstdChannel(bundle, channelIndex, start, end, 16)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(values))
	for i, v := range values {
		out[i] = int16(v)
	}
	return out, nil
}

func DecodeGraphZstdInt24Channel(bundle []byte, channelIndex, start, end int) ([]int32, error) {
	return decodeGraphZstdChannel(bundle, channelIndex, start, end, 24)
}

func decodeGraphZstdChannel(bundle []byte, channelIndex, start, end int, sampleBits uint8) ([]int32, error) {
	h, err := ParseGraphZstd(bundle)
	if err != nil {
		return nil, err
	}
	if h.BitsPerSample != sampleBits || channelIndex < 0 || channelIndex >= len(h.ChannelIDs) || start < 0 || end < start || end > int(h.NumSamples) {
		return nil, fmt.Errorf("gzrb: invalid decode request")
	}
	out := make([]int32, 0, end-start)
	position := 0
	var dictionary []byte
	var dictDecoder *zstd.Decoder
	defer func() {
		if dictDecoder != nil {
			dictDecoder.Close()
		}
	}()
	for segIndex, s := range h.Segments {
		segEnd := position + int(s.count)
		if segEnd > start && position < end {
			compressed := bundle[int(s.offset) : int(s.offset)+int(s.size)]
			var raw []byte
			if segIndex == 0 {
				raw, err = block.DecompressZstdRaw(compressed)
			} else {
				if dictionary == nil {
					first := h.Segments[0]
					dictionary, err = block.DecompressZstdRaw(bundle[int(first.offset) : int(first.offset)+int(first.size)])
					if err == nil {
						dictDecoder, err = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(block.MaxInnerSize), zstd.WithDecoderDictRaw(graphZstdDictionaryID, dictionary))
					}
				}
				if err == nil {
					raw, err = dictDecoder.DecodeAll(compressed, nil)
				}
			}
			if err != nil {
				return nil, fmt.Errorf("gzrb: zstd: %w", err)
			}
			values, err := decodeGraphZstdSegment(raw, h, int(s.count), channelIndex)
			if err != nil {
				return nil, err
			}
			lo, hi := 0, len(values)
			if start > position {
				lo = start - position
			}
			if end < segEnd {
				hi = end - position
			}
			out = append(out, values[lo:hi]...)
		}
		position = segEnd
	}
	if len(out) != end-start {
		return nil, fmt.Errorf("gzrb: decoded range mismatch")
	}
	return out, nil
}

func decodeGraphZstdSegment(raw []byte, h GraphZstdHeader, count, target int) ([]int32, error) {
	nCh := len(h.ChannelIDs)
	bytesPerSample := int(h.BitsPerSample+7) / 8
	if count <= 0 || len(raw) != count*nCh*bytesPerSample {
		return nil, fmt.Errorf("gzrb: raw segment size mismatch")
	}
	spatial := make([][]uint32, nCh)
	for ch := range spatial {
		spatial[ch] = make([]uint32, count)
	}
	off := 0
	for ch := 0; ch < nCh; ch++ {
		var prev1, prev2 uint32
		for i := 0; i < count; i++ {
			var residual uint32
			if h.BitsPerSample == 16 {
				residual = uint32(binary.LittleEndian.Uint16(raw[off : off+2]))
				off += 2
			} else {
				residual = uint32(raw[off]) | uint32(raw[off+1])<<8 | uint32(raw[off+2])<<16
				off += 3
			}
			value := residual
			if i >= 2 {
				value += 2*prev1 - prev2
			}
			if h.BitsPerSample == 16 {
				value &= 0xffff
			} else {
				value &= 0xffffff
			}
			spatial[ch][i] = value
			prev2, prev1 = prev1, value
		}
	}
	current := make([]uint32, nCh)
	out := make([]int32, count)
	for i := 0; i < count; i++ {
		for ch := 0; ch < nCh; ch++ {
			value := spatial[ch][i]
			if h.Parents[ch] != grrbNoParent {
				parent := int(h.Parents[ch])
				parentValue := signSample(current[parent], h.BitsPerSample)
				value += uint32(graphScaleSample(parentValue, h.CoefficientsQ12[ch]))
			}
			if h.BitsPerSample == 16 {
				value &= 0xffff
			} else {
				value &= 0xffffff
			}
			current[ch] = value
		}
		out[i] = signSample(current[target], h.BitsPerSample)
	}
	return out, nil
}

func signSample(value uint32, sampleBits uint8) int32 {
	if sampleBits == 16 {
		return int32(int16(uint16(value)))
	}
	value &= 0xffffff
	if value&0x800000 != 0 {
		value |= 0xff000000
	}
	return int32(value)
}
