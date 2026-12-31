package multichannel

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
)

const (
	mcrbMagic           = "MCRB"
	mcrbVersion         = 1
	mcrbEntrySize       = 12
	mcrbHeaderFixedSize = 16
)

type mcrbEntry struct {
	ChannelID uint16
	Offset    uint32
	Size      uint32
}

// MCRiceHeader describes a parsed multi-channel predictive Rice bundle.
type MCRiceHeader struct {
	BitsPerSample uint8
	ChannelIDs    []uint16
	SampleRate    uint32
	NumSamples    uint32
	Payloads      [][]byte
}

func mcrbHeaderSize(numChannels int) int {
	return mcrbHeaderFixedSize + numChannels*mcrbEntrySize + 4 // + header CRC
}

// EncodeMCRiceInt16 编码对齐的多通道 int16。
// 通道 0 直接存；后续通道存相对通道 0 的可逆残差，再各自 Predictive Rice。
func EncodeMCRiceInt16(channels [][]int16, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	return encodeMCRice(channels, channelIDs, 16, sampleRate)
}

// EncodeMCRiceInt24 encodes aligned multi-channel int24 data.
func EncodeMCRiceInt24(channels [][]int32, channelIDs []uint16, sampleRate float64) ([]byte, error) {
	return encodeMCRice(channels, channelIDs, 24, sampleRate)
}

func encodeMCRice[T int16 | int32](channels [][]T, channelIDs []uint16, bits uint8, sampleRate float64) ([]byte, error) {
	if len(channels) != len(channelIDs) {
		return nil, fmt.Errorf("mcrb: channel data/id count mismatch")
	}
	nCh := len(channels)
	if nCh < 2 || nCh > 65535 {
		return nil, fmt.Errorf("mcrb: channel count %d out of range", nCh)
	}
	n := len(channels[0])
	if n == 0 {
		return nil, fmt.Errorf("mcrb: empty samples")
	}
	for i, ch := range channels {
		if len(ch) != n {
			return nil, fmt.Errorf("mcrb: channel %d length %d != %d", i, len(ch), n)
		}
	}

	payloads := make([][]byte, nCh)
	ref := channels[0]
	// The Rice encoder consumes each row synchronously. Reuse the widened
	// reference buffer for every residual, keeping the original input intact.
	residual := make([]int32, n)
	first := pcmRow(ref, residual)
	var err error
	payloads[0], err = rice.EncodePredictiveRiceInt32(first)
	if err != nil {
		return nil, err
	}
	for ch := 1; ch < nCh; ch++ {
		src := channels[ch]
		for i := 0; i < n; i++ {
			residual[i] = int32(src[i]) - int32(ref[i])
		}
		payloads[ch], err = rice.EncodePredictiveRiceInt32(residual)
		if err != nil {
			return nil, err
		}
	}

	hdrSize := mcrbHeaderSize(nCh)
	payloadStart := hdrSize
	total := hdrSize + 4 // bundle CRC
	for _, p := range payloads {
		total += len(p)
	}
	out := make([]byte, total)
	copy(out[0:4], mcrbMagic)
	out[4] = mcrbVersion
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
		entryOff := mcrbHeaderFixedSize + i*mcrbEntrySize
		binary.LittleEndian.PutUint16(out[entryOff:entryOff+2], id)
		binary.LittleEndian.PutUint32(out[entryOff+4:entryOff+8], uint32(pos))
		binary.LittleEndian.PutUint32(out[entryOff+8:entryOff+12], uint32(len(payloads[i])))
		copy(out[pos:], payloads[i])
		pos += len(payloads[i])
	}
	hdrCRCOff := mcrbHeaderFixedSize + nCh*mcrbEntrySize
	binary.LittleEndian.PutUint32(out[hdrCRCOff:hdrCRCOff+4], crc32.ChecksumIEEE(out[:hdrCRCOff]))
	binary.LittleEndian.PutUint32(out[pos:pos+4], crc32.ChecksumIEEE(out[:pos]))
	return out, nil
}

// ParseMCRice parses and validates a multi-channel Rice bundle.
func ParseMCRice(data []byte) (MCRiceHeader, error) {
	return parseMCRice(data, true)
}

func parseMCRice(data []byte, verify bool) (MCRiceHeader, error) {
	if len(data) < mcrbHeaderFixedSize+4 {
		return MCRiceHeader{}, fmt.Errorf("mcrb: too short")
	}
	if string(data[:4]) != mcrbMagic {
		return MCRiceHeader{}, fmt.Errorf("mcrb: bad magic")
	}
	if data[4] != mcrbVersion {
		return MCRiceHeader{}, fmt.Errorf("mcrb: unsupported version %d", data[4])
	}
	bits := data[5]
	nCh := int(binary.LittleEndian.Uint16(data[6:8]))
	if nCh < 2 {
		return MCRiceHeader{}, fmt.Errorf("mcrb: invalid channel count %d", nCh)
	}
	hdrCRCOff := mcrbHeaderFixedSize + nCh*mcrbEntrySize
	hdrSize := hdrCRCOff + 4
	if len(data) < hdrSize+4 {
		return MCRiceHeader{}, fmt.Errorf("mcrb: truncated header")
	}
	wantHdrCRC := binary.LittleEndian.Uint32(data[hdrCRCOff:hdrSize])
	if verify && crc32.ChecksumIEEE(data[:hdrCRCOff]) != wantHdrCRC {
		return MCRiceHeader{}, fmt.Errorf("mcrb: header CRC mismatch")
	}

	ids := make([]uint16, nCh)
	payloads := make([][]byte, nCh)
	for i := 0; i < nCh; i++ {
		entryOff := mcrbHeaderFixedSize + i*mcrbEntrySize
		ids[i] = binary.LittleEndian.Uint16(data[entryOff : entryOff+2])
		payloadOff := int(binary.LittleEndian.Uint32(data[entryOff+4 : entryOff+8]))
		payloadSize := int(binary.LittleEndian.Uint32(data[entryOff+8 : entryOff+12]))
		if payloadOff < hdrSize || payloadSize <= 0 || payloadOff+payloadSize > len(data)-4 {
			return MCRiceHeader{}, fmt.Errorf("mcrb: invalid payload span for channel %d", i)
		}
		payloads[i] = data[payloadOff : payloadOff+payloadSize]
	}
	wantBundleCRC := binary.LittleEndian.Uint32(data[len(data)-4:])
	if verify && crc32.ChecksumIEEE(data[:len(data)-4]) != wantBundleCRC {
		return MCRiceHeader{}, fmt.Errorf("mcrb: bundle CRC mismatch")
	}
	return MCRiceHeader{
		BitsPerSample: bits,
		ChannelIDs:    ids,
		SampleRate:    binary.LittleEndian.Uint32(data[8:12]),
		NumSamples:    binary.LittleEndian.Uint32(data[12:16]),
		Payloads:      payloads,
	}, nil
}

func DecodeMCRiceInt16Channel(bundle []byte, channelIndex, start, end int) ([]int16, error) {
	rows, err := DecodeMCRiceInt16Channels(bundle, []int{channelIndex}, start, end)
	if err != nil {
		return nil, err
	}
	return rows[0], nil
}

func DecodeMCRiceInt24Channel(bundle []byte, channelIndex, start, end int) ([]int32, error) {
	rows, err := DecodeMCRiceInt24Channels(bundle, []int{channelIndex}, start, end)
	if err != nil {
		return nil, err
	}
	return rows[0], nil
}

func DecodeMCRiceInt16Channels(bundle []byte, indices []int, start, end int) ([][]int16, error) {
	return DecodeMCRiceChannels[int16](bundle, indices, start, end, true)
}

func DecodeMCRiceInt24Channels(bundle []byte, indices []int, start, end int) ([][]int32, error) {
	return DecodeMCRiceChannels[int32](bundle, indices, start, end, true)
}

func DecodeMCRiceChannels[T int16 | int32](bundle []byte, indices []int, sampleStart, sampleEnd int, verify bool) ([][]T, error) {
	hdr, err := parseMCRice(bundle, verify)
	if err != nil {
		return nil, err
	}
	if err := checkDepth[T](hdr.BitsPerSample); err != nil {
		return nil, err
	}
	n := int(hdr.NumSamples)
	for _, index := range indices {
		if index < 0 || index >= len(hdr.Payloads) {
			return nil, fmt.Errorf("mcrb: channel index %d out of range", index)
		}
	}
	if sampleStart < 0 || sampleStart > sampleEnd || sampleEnd > n {
		return nil, fmt.Errorf("mcrb: invalid range [%d:%d)", sampleStart, sampleEnd)
	}
	if sampleStart == sampleEnd {
		return make([][]T, len(indices)), nil
	}
	ref, err := rice.DecodePredictiveRiceInt32Range(hdr.Payloads[0], n, sampleStart, sampleEnd)
	if err != nil {
		return nil, err
	}

	out := make([][]T, len(indices))
	var residual []int32
	for i, index := range indices {
		row := make([]T, len(ref))
		if index == 0 {
			for j, v := range ref {
				sample := v
				if int32(T(sample)) != sample {
					return nil, fmt.Errorf("mcrb: sample exceeds 16-bit range")
				}
				row[j] = T(sample)
			}
		} else {
			residual, err = rice.DecodeInt32RangeInto(residual, hdr.Payloads[index], n, sampleStart, sampleEnd)
			if err != nil {
				return nil, err
			}
			for j, v := range ref {
				sample := v + residual[j]
				if int32(T(sample)) != sample {
					return nil, fmt.Errorf("mcrb: sample exceeds 16-bit range")
				}
				row[j] = T(sample)
			}
		}
		out[i] = row
	}
	return out, nil
}

func checkDepth[T int16 | int32](bits uint8) error {
	var sample T
	expected := uint8(24)
	if _, ok := any(sample).(int16); ok {
		expected = 16
	}
	if bits != expected {
		return fmt.Errorf("multichannel: expected %d-bit, got %d-bit", expected, bits)
	}
	return nil
}
