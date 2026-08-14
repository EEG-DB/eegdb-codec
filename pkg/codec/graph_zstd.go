package codec

import (
	"bytes"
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
	graphZstdMagic          = "GZRB"
	graphZstdVersionV1      = 1
	graphZstdVersionV2      = 2
	graphZstdVersionV3      = 3
	graphZstdVersionV4      = 4
	graphZstdVersion        = 5
	graphZstdFixedHeader    = 24
	graphZstdChannelSize    = 8
	graphZstdSegmentSizeV1  = 12
	graphZstdSegmentSizeV2  = 16
	graphZstdSegmentSize    = 12
	graphZstdDictionaryID   = 0x475a5242
	graphZstdModeOrderMask  = 0x03
	graphZstdModeSpatial    = 0x04
	graphZstdModeExceptions = 0x08
	graphZstdCountMaskV3    = 1<<29 - 1
	graphZstdCountMask      = 1<<28 - 1
)

var graphZstdSegmentScales = [...]int{2, 4, 8}

type graphZstdSegment struct {
	count  uint32
	offset uint32
	size   uint32
	mode   uint8
}

type graphZstdFirstCandidate struct {
	mode       uint8
	raw        []byte
	exceptions []byte
	compressed []byte
}

// GraphZstdHeader describes a segmented graph-residual Zstd bundle.
type GraphZstdHeader struct {
	Version         uint8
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
	n := len(channels[0])
	if n == 0 {
		return nil, fmt.Errorf("gzrb: empty samples")
	}
	for ch := range channels {
		if len(channels[ch]) != n {
			return nil, fmt.Errorf("gzrb: channel %d length mismatch", ch)
		}
	}
	graphParents, graphCoefficients := chooseGraphZstdParents(channels, sampleBits)
	baseSegmentSamples := segment.SamplesForRate(sampleRate)
	if baseSegmentSamples < 1 {
		baseSegmentSamples = 1
	}
	var best []byte
	dictEncoder, err := zstd.NewWriter(nil,
		zstd.WithEncoderLevel(zstd.SpeedBetterCompression),
		zstd.WithEncoderConcurrency(1),
		zstd.WithLowerEncoderMem(true))
	if err != nil {
		return nil, fmt.Errorf("gzrb: dictionary encoder: %w", err)
	}
	defer dictEncoder.Close()
	previousSegmentSamples := 0
	for _, scale := range graphZstdSegmentScales {
		segmentSamples := baseSegmentSamples * scale
		if segmentSamples < 2 {
			segmentSamples = 2
		}
		if segmentSamples > n {
			segmentSamples = n
		}
		if segmentSamples > graphZstdCountMask {
			segmentSamples = graphZstdCountMask
		}
		if segmentSamples == previousSegmentSamples {
			continue
		}
		previousSegmentSamples = segmentSamples
		firstCandidates, bestFirst := chooseGraphZstdFirstCandidates(channels, graphParents, graphCoefficients, sampleBits, segmentSamples)
		seedCandidates := []graphZstdFirstCandidate{bestFirst}
		for _, fallbackMode := range []uint8{2, graphZstdModeSpatial | 2} {
			if fallbackMode&graphZstdModeSpatial != 0 && !hasGraphZstdParents(graphParents) {
				continue
			}
			for _, candidate := range firstCandidates {
				if candidate.mode == fallbackMode {
					seedCandidates = append(seedCandidates, candidate)
					break
				}
			}
		}
		for i, firstCandidate := range seedCandidates {
			duplicate := false
			for _, previous := range seedCandidates[:i] {
				duplicate = duplicate || firstCandidate.mode == previous.mode && bytes.Equal(firstCandidate.raw, previous.raw) && bytes.Equal(firstCandidate.exceptions, previous.exceptions)
			}
			if duplicate {
				continue
			}
			bundle, err := encodeAdaptiveGraphZstdBundlePacked(channels, channelIDs, sampleBits, sampleRate, segmentSamples, graphParents, graphCoefficients, firstCandidate, i == 0, graphZstdVersion, dictEncoder)
			if err != nil {
				return nil, err
			}
			if best == nil || len(bundle) < len(best) {
				best = bundle
			}
		}
	}
	return best, nil
}

func encodeGraphZstdBundle(channels [][]int32, channelIDs []uint16, sampleBits uint8, sampleRate float64, segmentSamples int, parents []int16, coefficients []int32, dictEncoder *zstd.Encoder) ([]byte, error) {
	n, nCh := len(channels[0]), len(channels)
	segmentCount := (n + segmentSamples - 1) / segmentSamples
	headerSize := graphZstdFixedHeader + nCh*graphZstdChannelSize + segmentCount*graphZstdSegmentSizeV1 + 4
	out := make([]byte, headerSize)
	copy(out[:4], graphZstdMagic)
	out[4], out[5] = graphZstdVersionV1, sampleBits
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
	for segIndex, start := 0, 0; start < n; segIndex, start = segIndex+1, start+segmentSamples {
		end := start + segmentSamples
		if end > n {
			end = n
		}
		raw := encodeGraphZstdSegment(channels, parents, coefficients, sampleBits, start, end, true, 2)
		var compressed []byte
		if dictionary == nil {
			dictionary = append([]byte(nil), raw...)
			compressed = block.CompressZstdRaw(raw)
			if segmentCount > 1 {
				if err := dictEncoder.ResetWithOptions(nil, zstd.WithEncoderDictRaw(graphZstdDictionaryID, dictionary)); err != nil {
					return nil, fmt.Errorf("gzrb: dictionary encoder: %w", err)
				}
			}
		} else {
			compressed = dictEncoder.EncodeAll(raw, nil)
		}
		entry := segmentTable + segIndex*graphZstdSegmentSizeV1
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

func encodeAdaptiveGraphZstdBundleV2(channels [][]int32, channelIDs []uint16, sampleBits uint8, sampleRate float64, segmentSamples int, parents []int16, coefficients []int32, dictEncoder *zstd.Encoder) ([]byte, error) {
	n, nCh := len(channels[0]), len(channels)
	segmentCount := (n + segmentSamples - 1) / segmentSamples
	headerSize := graphZstdFixedHeader + nCh*graphZstdChannelSize + segmentCount*graphZstdSegmentSizeV2 + 4
	out := make([]byte, headerSize)
	copy(out[:4], graphZstdMagic)
	out[4], out[5] = graphZstdVersionV2, sampleBits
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
	hasSpatial := false
	for _, parent := range parents {
		if parent != grrbNoParent {
			hasSpatial = true
			break
		}
	}
	for segIndex, start := 0, 0; start < n; segIndex, start = segIndex+1, start+segmentSamples {
		end := start + segmentSamples
		if end > n {
			end = n
		}
		var bestRaw, bestCompressed []byte
		var bestMode uint8
		for spatial := 0; spatial <= 1; spatial++ {
			if spatial == 1 && !hasSpatial {
				continue
			}
			for order := uint8(0); order <= 2; order++ {
				raw := encodeGraphZstdSegment(channels, parents, coefficients, sampleBits, start, end, spatial == 1, order)
				var compressed []byte
				if dictionary == nil {
					compressed = block.CompressZstdRaw(raw)
				} else {
					compressed = dictEncoder.EncodeAll(raw, nil)
				}
				if bestCompressed == nil || len(compressed) < len(bestCompressed) {
					bestRaw, bestCompressed = raw, compressed
					bestMode = order
					if spatial == 1 {
						bestMode |= graphZstdModeSpatial
					}
				}
			}
		}
		if dictionary == nil {
			dictionary = bestRaw
			if segmentCount > 1 {
				if err := dictEncoder.ResetWithOptions(nil, zstd.WithEncoderDictRaw(graphZstdDictionaryID, dictionary)); err != nil {
					return nil, fmt.Errorf("gzrb: dictionary encoder: %w", err)
				}
			}
		}
		entry := segmentTable + segIndex*graphZstdSegmentSizeV2
		binary.LittleEndian.PutUint32(out[entry:entry+4], uint32(end-start))
		binary.LittleEndian.PutUint32(out[entry+4:entry+8], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[entry+8:entry+12], uint32(len(bestCompressed)))
		out[entry+12] = bestMode
		out = append(out, bestCompressed...)
	}
	headerCRCOff := headerSize - 4
	binary.LittleEndian.PutUint32(out[headerCRCOff:headerSize], crc32.ChecksumIEEE(out[:headerCRCOff]))
	var bundleCRC [4]byte
	binary.LittleEndian.PutUint32(bundleCRC[:], crc32.ChecksumIEEE(out))
	out = append(out, bundleCRC[:]...)
	return out, nil
}

func hasGraphZstdParents(parents []int16) bool {
	for _, parent := range parents {
		if parent != grrbNoParent {
			return true
		}
	}
	return false
}

func chooseGraphZstdFirstCandidates(channels [][]int32, parents []int16, coefficients []int32, sampleBits uint8, segmentSamples int) ([]graphZstdFirstCandidate, graphZstdFirstCandidate) {
	end := min(segmentSamples, len(channels[0]))
	bestSize := int(^uint(0) >> 1)
	var best graphZstdFirstCandidate
	var candidates []graphZstdFirstCandidate
	spatialVariants := 1
	if hasGraphZstdParents(parents) {
		spatialVariants = 2
	}
	for spatial := 0; spatial < spatialVariants; spatial++ {
		for order := uint8(0); order <= 2; order++ {
			raw := encodeGraphZstdSegment(channels, parents, coefficients, sampleBits, 0, end, spatial == 1, order)
			compressed := block.CompressZstdRaw(raw)
			mode := order
			if spatial == 1 {
				mode |= graphZstdModeSpatial
			}
			candidate := graphZstdFirstCandidate{mode: mode, raw: raw, compressed: compressed}
			candidates = append(candidates, candidate)
			if len(compressed) < bestSize {
				bestSize = len(compressed)
				best = candidate
			}
			for _, exceptionCandidate := range encodeGraphZstdExceptionCandidates(raw, sampleBits, len(channels)) {
				exceptionRaw, exceptions := exceptionCandidate.raw, exceptionCandidate.exceptions
				exceptionCompressed := packGraphZstdExceptionPayload(block.CompressZstdRaw(exceptionRaw), exceptions)
				exceptionMode := mode | graphZstdModeExceptions
				candidate := graphZstdFirstCandidate{mode: exceptionMode, raw: exceptionRaw, exceptions: exceptions, compressed: exceptionCompressed}
				candidates = append(candidates, candidate)
				if len(exceptionCompressed) < bestSize {
					bestSize, best = len(exceptionCompressed), candidate
				}
			}
		}
	}
	return candidates, best
}

func encodeAdaptiveGraphZstdBundlePacked(channels [][]int32, channelIDs []uint16, sampleBits uint8, sampleRate float64, segmentSamples int, parents []int16, coefficients []int32, firstCandidate graphZstdFirstCandidate, adaptive bool, version uint8, dictEncoder *zstd.Encoder) ([]byte, error) {
	n, nCh := len(channels[0]), len(channels)
	segmentCount := (n + segmentSamples - 1) / segmentSamples
	headerSize := graphZstdFixedHeader + nCh*graphZstdChannelSize + segmentCount*graphZstdSegmentSize + 4
	out := make([]byte, headerSize)
	copy(out[:4], graphZstdMagic)
	out[4], out[5] = version, sampleBits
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
	hasSpatial := hasGraphZstdParents(parents)
	for segIndex, start := 0, 0; start < n; segIndex, start = segIndex+1, start+segmentSamples {
		end := min(start+segmentSamples, n)
		var bestRaw, bestCompressed []byte
		bestMode := firstCandidate.mode
		first := dictionary == nil
		if first {
			bestRaw, bestCompressed = firstCandidate.raw, firstCandidate.compressed
		} else {
			for spatial := 0; spatial <= 1; spatial++ {
				if spatial == 1 && !hasSpatial {
					continue
				}
				for order := uint8(0); order <= 2; order++ {
					mode := order
					if spatial == 1 {
						mode |= graphZstdModeSpatial
					}
					if !adaptive && mode != firstCandidate.mode {
						continue
					}
					raw := encodeGraphZstdSegment(channels, parents, coefficients, sampleBits, start, end, spatial == 1, order)
					candidates := []graphZstdFirstCandidate{{mode: mode, raw: raw}}
					if version >= graphZstdVersionV4 {
						for _, exceptionCandidate := range encodeGraphZstdExceptionCandidates(raw, sampleBits, nCh) {
							candidates = append(candidates, graphZstdFirstCandidate{mode: mode | graphZstdModeExceptions, raw: exceptionCandidate.raw, exceptions: exceptionCandidate.exceptions})
						}
					}
					for _, candidate := range candidates {
						if candidate.raw == nil || !adaptive && candidate.mode != firstCandidate.mode {
							continue
						}
						compressed := dictEncoder.EncodeAll(candidate.raw, nil)
						if candidate.mode&graphZstdModeExceptions != 0 {
							compressed = packGraphZstdExceptionPayload(compressed, candidate.exceptions)
						}
						if bestCompressed == nil || len(compressed) < len(bestCompressed) {
							bestRaw, bestCompressed, bestMode = candidate.raw, compressed, candidate.mode
						}
					}
				}
			}
		}
		if first {
			dictionary = bestRaw
			if segmentCount > 1 {
				if err := dictEncoder.ResetWithOptions(nil, zstd.WithEncoderDictRaw(graphZstdDictionaryID, dictionary)); err != nil {
					return nil, fmt.Errorf("gzrb: dictionary encoder: %w", err)
				}
			}
		}
		entry := segmentTable + segIndex*graphZstdSegmentSize
		modeShift := uint(29)
		if version >= graphZstdVersionV4 {
			modeShift = 28
		}
		packedCount := uint32(end-start) | uint32(bestMode)<<modeShift
		binary.LittleEndian.PutUint32(out[entry:entry+4], packedCount)
		binary.LittleEndian.PutUint32(out[entry+4:entry+8], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[entry+8:entry+12], uint32(len(bestCompressed)))
		out = append(out, bestCompressed...)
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

func encodeGraphZstdSegment(channels [][]int32, parents []int16, coefficients []int32, sampleBits uint8, start, end int, spatialPredict bool, order uint8) []byte {
	nCh := len(channels)
	bytesPerSample := int(sampleBits+7) / 8
	out := make([]byte, 0, (end-start)*nCh*bytesPerSample)
	for ch := 0; ch < nCh; ch++ {
		var prev1, prev2 uint32
		for i := start; i < end; i++ {
			local := i - start
			spatial := uint32(channels[ch][i])
			if spatialPredict && parents[ch] != grrbNoParent {
				spatial -= uint32(graphScaleSample(channels[int(parents[ch])][i], coefficients[ch]))
			}
			if sampleBits == 16 {
				spatial &= 0xffff
			} else {
				spatial &= 0xffffff
			}
			residual := spatial
			if order == 1 && local >= 1 {
				residual -= prev1
			} else if order == 2 && local >= 2 {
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

func encodeGraphZstdExceptionRaw(raw []byte, sampleBits uint8) ([]byte, []byte) {
	candidate := encodeGraphZstdExceptionRawBudget(raw, sampleBits, 1, 64, false)
	return candidate.raw, candidate.exceptions
}

func encodeGraphZstdExceptionCandidates(raw []byte, sampleBits uint8, channelCount int) []graphZstdFirstCandidate {
	var candidates []graphZstdFirstCandidate
	for _, divisor := range [...]int{0, 256, 128, 64, 32} {
		global := encodeGraphZstdExceptionRawBudget(raw, sampleBits, channelCount, divisor, false)
		variants := []graphZstdFirstCandidate{global}
		if channelCount > 1 {
			perChannel := encodeGraphZstdExceptionRawBudget(raw, sampleBits, channelCount, divisor, true)
			if perChannel.raw != nil && len(perChannel.raw)+len(perChannel.exceptions) < len(global.raw)+len(global.exceptions) {
				variants = append(variants, perChannel)
			}
		}
		for _, candidate := range variants {
			if candidate.raw == nil {
				continue
			}
			duplicate := false
			for _, previous := range candidates {
				if bytes.Equal(candidate.raw, previous.raw) && bytes.Equal(candidate.exceptions, previous.exceptions) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				candidates = append(candidates, candidate)
			}
		}
	}
	return candidates
}

func encodeGraphZstdExceptionRawBudget(raw []byte, sampleBits uint8, channelCount, divisor int, perChannel bool) graphZstdFirstCandidate {
	bytesPerSample := int(sampleBits+7) / 8
	words := len(raw) / bytesPerSample
	if words < 2 || words*bytesPerSample != len(raw) || channelCount < 1 || words%channelCount != 0 {
		return graphZstdFirstCandidate{}
	}
	var histogram [25]int
	for i := 0; i < words; i++ {
		off := i * bytesPerSample
		var value uint32
		if sampleBits == 16 {
			value = uint32(binary.LittleEndian.Uint16(raw[off : off+2]))
		} else {
			value = uint32(raw[off]) | uint32(raw[off+1])<<8 | uint32(raw[off+2])<<16
		}
		signed := int64(signSample(value, sampleBits))
		if signed < 0 {
			signed = -signed
		}
		histogram[bits.Len64(uint64(signed))]++
	}
	maxExceptions := 0
	if divisor > 0 {
		maxExceptions = max(2, words/divisor)
	}
	selected, cutoffBits := 0, 0
	if maxExceptions == 0 {
		cutoffBits = int(sampleBits) + 1
	} else {
		for bit := int(sampleBits); bit >= 2; bit-- {
			if selected+histogram[bit] > maxExceptions {
				break
			}
			selected += histogram[bit]
			if histogram[bit] != 0 {
				cutoffBits = bit
			}
		}
	}
	if maxExceptions > 0 && (selected < 2 || cutoffBits == 0) {
		return graphZstdFirstCandidate{}
	}
	threshold := int64(1<<(cutoffBits-1)) - 1
	mainValues := make([]uint32, words)
	widthCount := 1
	if perChannel {
		widthCount = channelCount
	}
	bitWidths := make([]int, widthCount)
	for i := range bitWidths {
		bitWidths[i] = 1
	}
	headerSize := widthCount
	if perChannel {
		headerSize++
	}
	exceptions := make([]byte, headerSize, headerSize+selected*(bytesPerSample+2)+binary.MaxVarintLen32)
	exceptions = binary.AppendUvarint(exceptions, uint64(selected))
	samplesPerChannel := words / channelCount
	previous := 0
	written := 0
	for i := 0; i < words; i++ {
		off := i * bytesPerSample
		var value uint32
		if sampleBits == 16 {
			value = uint32(binary.LittleEndian.Uint16(raw[off : off+2]))
		} else {
			value = uint32(raw[off]) | uint32(raw[off+1])<<8 | uint32(raw[off+2])<<16
		}
		signed := int64(signSample(value, sampleBits))
		magnitude := signed
		if magnitude < 0 {
			magnitude = -magnitude
		}
		if magnitude <= threshold {
			zigzag := uint32(signed<<1) ^ uint32(signed>>63)
			mainValues[i] = zigzag
			widthIndex := 0
			if perChannel {
				widthIndex = i / samplesPerChannel
			}
			bitWidths[widthIndex] = max(bitWidths[widthIndex], bits.Len32(zigzag))
			continue
		}
		delta := i
		if written > 0 {
			delta -= previous
		}
		exceptions = binary.AppendUvarint(exceptions, uint64(delta))
		exceptions = append(exceptions, raw[off:off+bytesPerSample]...)
		previous = i
		written++
	}
	if written != selected {
		return graphZstdFirstCandidate{}
	}
	if perChannel {
		exceptions[0] = 0x80
		for ch, width := range bitWidths {
			exceptions[1+ch] = byte(width)
		}
	} else {
		exceptions[0] = byte(bitWidths[0])
	}
	mainCapacity := 0
	for _, width := range bitWidths {
		values := words
		if perChannel {
			values = samplesPerChannel
		}
		mainCapacity += (values*width + 7) / 8
	}
	main := make([]byte, 0, mainCapacity)
	for ch, bitWidth := range bitWidths {
		start, end := 0, words
		if perChannel {
			start, end = ch*samplesPerChannel, (ch+1)*samplesPerChannel
		}
		var accumulator uint64
		var accumulatorBits uint
		for _, value := range mainValues[start:end] {
			accumulator |= uint64(value) << accumulatorBits
			accumulatorBits += uint(bitWidth)
			for accumulatorBits >= 8 {
				main = append(main, byte(accumulator))
				accumulator >>= 8
				accumulatorBits -= 8
			}
		}
		if accumulatorBits != 0 {
			main = append(main, byte(accumulator))
		}
		if !perChannel {
			break
		}
	}
	return graphZstdFirstCandidate{raw: main, exceptions: exceptions}
}

func packGraphZstdExceptionPayload(compressed, exceptions []byte) []byte {
	out := make([]byte, 4, 4+len(compressed)+len(exceptions))
	binary.LittleEndian.PutUint32(out, uint32(len(compressed)))
	out = append(out, compressed...)
	out = append(out, exceptions...)
	return out
}

func splitGraphZstdExceptionPayload(payload []byte) ([]byte, []byte, error) {
	if len(payload) < 5 {
		return nil, nil, fmt.Errorf("gzrb: truncated exception payload")
	}
	compressedSize := int(binary.LittleEndian.Uint32(payload[:4]))
	if compressedSize <= 0 || compressedSize > len(payload)-5 {
		return nil, nil, fmt.Errorf("gzrb: invalid exception payload")
	}
	return payload[4 : 4+compressedSize], payload[4+compressedSize:], nil
}

func restoreGraphZstdExceptions(raw, exceptions []byte, expected int, sampleBits uint8) ([]byte, error) {
	return restoreGraphZstdExceptionsLayout(raw, exceptions, expected, sampleBits, graphZstdVersionV4, 1)
}

func restoreGraphZstdExceptionsLayout(raw, exceptions []byte, expected int, sampleBits, version uint8, channelCount int) ([]byte, error) {
	bytesPerSample := int(sampleBits+7) / 8
	if expected <= 0 || expected%bytesPerSample != 0 || len(exceptions) < 2 || channelCount < 1 {
		return nil, fmt.Errorf("gzrb: invalid exception stream")
	}
	words := expected / bytesPerSample
	if words%channelCount != 0 {
		return nil, fmt.Errorf("gzrb: invalid exception channel layout")
	}
	perChannel := version >= graphZstdVersion && exceptions[0] == 0x80
	bitWidths := []byte{exceptions[0]}
	exceptions = exceptions[1:]
	if perChannel {
		if len(exceptions) < channelCount+1 {
			return nil, fmt.Errorf("gzrb: truncated exception widths")
		}
		bitWidths = exceptions[:channelCount]
		exceptions = exceptions[channelCount:]
	}
	samplesPerChannel := words / channelCount
	expectedPacked := 0
	for _, bitWidth := range bitWidths {
		if bitWidth == 0 || bitWidth > sampleBits {
			return nil, fmt.Errorf("gzrb: invalid exception bit width")
		}
		values := words
		if perChannel {
			values = samplesPerChannel
		}
		expectedPacked += (values*int(bitWidth) + 7) / 8
	}
	if len(raw) != expectedPacked {
		return nil, fmt.Errorf("gzrb: invalid packed exception size")
	}
	residuals := make([]byte, expected)
	rawOffset := 0
	for ch, widthByte := range bitWidths {
		bitWidth := int(widthByte)
		start, end := 0, words
		if perChannel {
			start, end = ch*samplesPerChannel, (ch+1)*samplesPerChannel
		}
		var accumulator uint64
		var accumulatorBits uint
		mask := uint64(1<<bitWidth) - 1
		for i := start; i < end; i++ {
			for accumulatorBits < uint(bitWidth) {
				accumulator |= uint64(raw[rawOffset]) << accumulatorBits
				rawOffset++
				accumulatorBits += 8
			}
			zigzag := uint32(accumulator & mask)
			accumulator >>= uint(bitWidth)
			accumulatorBits -= uint(bitWidth)
			value := uint32(int32(zigzag>>1) ^ -int32(zigzag&1))
			off := i * bytesPerSample
			if sampleBits == 16 {
				binary.LittleEndian.PutUint16(residuals[off:off+2], uint16(value))
			} else {
				residuals[off], residuals[off+1], residuals[off+2] = byte(value), byte(value>>8), byte(value>>16)
			}
		}
		if !perChannel {
			break
		}
	}
	count, n := binary.Uvarint(exceptions)
	if n <= 0 || count > uint64(expected/bytesPerSample) {
		return nil, fmt.Errorf("gzrb: invalid exception count")
	}
	exceptions = exceptions[n:]
	position := 0
	for i := uint64(0); i < count; i++ {
		delta, used := binary.Uvarint(exceptions)
		if used <= 0 || delta > uint64(words) {
			return nil, fmt.Errorf("gzrb: invalid exception position")
		}
		exceptions = exceptions[used:]
		if i == 0 {
			position = int(delta)
		} else {
			if delta == 0 || int(delta) > words-position-1 {
				return nil, fmt.Errorf("gzrb: duplicate exception position")
			}
			position += int(delta)
		}
		off := position * bytesPerSample
		if position < 0 || off+bytesPerSample > expected || len(exceptions) < bytesPerSample {
			return nil, fmt.Errorf("gzrb: exception position out of range")
		}
		copy(residuals[off:off+bytesPerSample], exceptions[:bytesPerSample])
		exceptions = exceptions[bytesPerSample:]
	}
	if len(exceptions) != 0 {
		return nil, fmt.Errorf("gzrb: trailing exception data")
	}
	return residuals, nil
}

func ParseGraphZstd(data []byte) (GraphZstdHeader, error) {
	if len(data) < graphZstdFixedHeader+4+4 || string(data[:4]) != graphZstdMagic || data[4] != graphZstdVersionV1 && data[4] != graphZstdVersionV2 && data[4] != graphZstdVersionV3 && data[4] != graphZstdVersionV4 && data[4] != graphZstdVersion {
		return GraphZstdHeader{}, fmt.Errorf("gzrb: invalid header")
	}
	version := data[4]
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
	segmentEntrySize := graphZstdSegmentSize
	if version == graphZstdVersionV2 {
		segmentEntrySize = graphZstdSegmentSizeV2
	}
	headerSize := graphZstdFixedHeader + nCh*graphZstdChannelSize + nSegments*segmentEntrySize + 4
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
		Version: version, BitsPerSample: sampleBits, SampleRate: binary.LittleEndian.Uint32(data[8:12]), NumSamples: nSamples,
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
		off := table + i*segmentEntrySize
		packedCount := binary.LittleEndian.Uint32(data[off : off+4])
		s := graphZstdSegment{count: packedCount, offset: binary.LittleEndian.Uint32(data[off+4 : off+8]), size: binary.LittleEndian.Uint32(data[off+8 : off+12])}
		if version == graphZstdVersionV1 {
			s.mode = graphZstdModeSpatial | 2
		} else if version == graphZstdVersionV2 {
			s.mode = data[off+12]
			if s.mode&^uint8(graphZstdModeSpatial|graphZstdModeOrderMask) != 0 || s.mode&graphZstdModeOrderMask > 2 || data[off+13] != 0 || data[off+14] != 0 || data[off+15] != 0 {
				return GraphZstdHeader{}, fmt.Errorf("gzrb: invalid segment mode %d", i)
			}
		} else if version == graphZstdVersionV3 {
			s.count = packedCount & graphZstdCountMaskV3
			s.mode = uint8(packedCount >> 29)
			if s.mode&graphZstdModeOrderMask > 2 {
				return GraphZstdHeader{}, fmt.Errorf("gzrb: invalid segment mode %d", i)
			}
		} else {
			s.count = packedCount & graphZstdCountMask
			s.mode = uint8(packedCount >> 28)
			if s.mode&graphZstdModeOrderMask > 2 {
				return GraphZstdHeader{}, fmt.Errorf("gzrb: invalid segment mode %d", i)
			}
		}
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
	channels, err := decodeGraphZstdChannels(bundle, []int{channelIndex}, start, end, 16)
	if err != nil {
		return nil, err
	}
	out := make([]int16, len(channels[0]))
	for i, v := range channels[0] {
		out[i] = int16(v)
	}
	return out, nil
}

// DecodeGraphZstdInt16AllChannels decodes a sample range for every channel
// while decompressing each intersecting Zstd segment only once.
func DecodeGraphZstdInt16AllChannels(bundle []byte, start, end int) ([][]int16, error) {
	h, err := ParseGraphZstd(bundle)
	if err != nil {
		return nil, err
	}
	indices := make([]int, len(h.ChannelIDs))
	for ch := range indices {
		indices[ch] = ch
	}
	values, err := decodeGraphZstdChannelsWithHeader(bundle, h, indices, start, end, 16)
	if err != nil {
		return nil, err
	}
	out := make([][]int16, len(values))
	for ch := range values {
		out[ch] = make([]int16, len(values[ch]))
		for i, v := range values[ch] {
			out[ch][i] = int16(v)
		}
	}
	return out, nil
}

func DecodeGraphZstdInt24Channel(bundle []byte, channelIndex, start, end int) ([]int32, error) {
	channels, err := decodeGraphZstdChannels(bundle, []int{channelIndex}, start, end, 24)
	if err != nil {
		return nil, err
	}
	return channels[0], nil
}

// DecodeGraphZstdInt24AllChannels decodes a sample range for every channel
// while decompressing each intersecting Zstd segment only once.
func DecodeGraphZstdInt24AllChannels(bundle []byte, start, end int) ([][]int32, error) {
	h, err := ParseGraphZstd(bundle)
	if err != nil {
		return nil, err
	}
	indices := make([]int, len(h.ChannelIDs))
	for ch := range indices {
		indices[ch] = ch
	}
	return decodeGraphZstdChannelsWithHeader(bundle, h, indices, start, end, 24)
}

func decodeGraphZstdChannels(bundle []byte, channelIndices []int, start, end int, sampleBits uint8) ([][]int32, error) {
	h, err := ParseGraphZstd(bundle)
	if err != nil {
		return nil, err
	}
	return decodeGraphZstdChannelsWithHeader(bundle, h, channelIndices, start, end, sampleBits)
}

func decodeGraphZstdChannelsWithHeader(bundle []byte, h GraphZstdHeader, channelIndices []int, start, end int, sampleBits uint8) ([][]int32, error) {
	if h.BitsPerSample != sampleBits || len(channelIndices) == 0 || start < 0 || end < start || end > int(h.NumSamples) {
		return nil, fmt.Errorf("gzrb: invalid decode request")
	}
	for _, channelIndex := range channelIndices {
		if channelIndex < 0 || channelIndex >= len(h.ChannelIDs) {
			return nil, fmt.Errorf("gzrb: invalid decode request")
		}
	}
	out := make([][]int32, len(channelIndices))
	for ch := range out {
		out[ch] = make([]int32, 0, end-start)
	}
	position := 0
	var dictionary []byte
	var dictDecoder *zstd.Decoder
	var err error
	defer func() {
		if dictDecoder != nil {
			dictDecoder.Close()
		}
	}()
	for segIndex, s := range h.Segments {
		segEnd := position + int(s.count)
		if segEnd > start && position < end {
			compressed := bundle[int(s.offset) : int(s.offset)+int(s.size)]
			var exceptions []byte
			if s.mode&graphZstdModeExceptions != 0 {
				compressed, exceptions, err = splitGraphZstdExceptionPayload(compressed)
				if err != nil {
					return nil, err
				}
			}
			var raw []byte
			if segIndex == 0 {
				raw, err = block.DecompressZstdRaw(compressed)
			} else {
				if dictionary == nil {
					first := h.Segments[0]
					firstCompressed := bundle[int(first.offset) : int(first.offset)+int(first.size)]
					if first.mode&graphZstdModeExceptions != 0 {
						firstCompressed, _, err = splitGraphZstdExceptionPayload(firstCompressed)
					}
					if err == nil {
						dictionary, err = block.DecompressZstdRaw(firstCompressed)
					}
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
			if s.mode&graphZstdModeExceptions != 0 {
				expectedRaw := int(s.count) * len(h.ChannelIDs) * int((h.BitsPerSample+7)/8)
				raw, err = restoreGraphZstdExceptionsLayout(raw, exceptions, expectedRaw, h.BitsPerSample, h.Version, len(h.ChannelIDs))
				if err != nil {
					return nil, err
				}
			}
			values, err := decodeGraphZstdSegment(raw, h, int(s.count), channelIndices, s.mode&graphZstdModeSpatial != 0, s.mode&graphZstdModeOrderMask)
			if err != nil {
				return nil, err
			}
			lo, hi := 0, int(s.count)
			if start > position {
				lo = start - position
			}
			if end < segEnd {
				hi = end - position
			}
			for ch := range out {
				out[ch] = append(out[ch], values[ch][lo:hi]...)
			}
		}
		position = segEnd
	}
	for ch := range out {
		if len(out[ch]) != end-start {
			return nil, fmt.Errorf("gzrb: decoded range mismatch")
		}
	}
	return out, nil
}

func decodeGraphZstdSegment(raw []byte, h GraphZstdHeader, count int, targets []int, spatialPredict bool, order uint8) ([][]int32, error) {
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
			if order == 1 && i >= 1 {
				value += prev1
			} else if order == 2 && i >= 2 {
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
	out := make([][]int32, len(targets))
	for ch := range out {
		out[ch] = make([]int32, count)
	}
	for i := 0; i < count; i++ {
		for ch := 0; ch < nCh; ch++ {
			value := spatial[ch][i]
			if spatialPredict && h.Parents[ch] != grrbNoParent {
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
		for ch, target := range targets {
			out[ch][i] = signSample(current[target], h.BitsPerSample)
		}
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
