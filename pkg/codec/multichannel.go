package codec

import "github.com/EEG-DB/eegdb-codec/internal/codec/multichannel"

type MCRiceHeader struct {
	BitsPerSample uint8
	ChannelIDs    []uint16
	SampleRate    uint32
	NumSamples    uint32
	Payloads      [][]byte
}

func EncodeMCRiceInt16(channels [][]int16, ids []uint16, rate float64) ([]byte, error) {
	return multichannel.EncodeMCRiceInt16(channels, ids, rate)
}
func EncodeMCRiceInt24(channels [][]int32, ids []uint16, rate float64) ([]byte, error) {
	return multichannel.EncodeMCRiceInt24(channels, ids, rate)
}
func ParseMCRice(data []byte) (MCRiceHeader, error) {
	h, err := multichannel.ParseMCRice(data)
	return MCRiceHeader{BitsPerSample: h.BitsPerSample, ChannelIDs: h.ChannelIDs, SampleRate: h.SampleRate, NumSamples: h.NumSamples, Payloads: h.Payloads}, err
}
func DecodeMCRiceInt16Channel(data []byte, channelIndex, start, end int) ([]int16, error) {
	return multichannel.DecodeMCRiceInt16Channel(data, channelIndex, start, end)
}
func DecodeMCRiceInt24Channel(data []byte, channelIndex, start, end int) ([]int32, error) {
	return multichannel.DecodeMCRiceInt24Channel(data, channelIndex, start, end)
}
func EncodeGraphRiceInt16(channels [][]int16, ids []uint16, rate float64) ([]byte, error) {
	return multichannel.EncodeGraphRiceInt16(channels, ids, rate)
}
func EncodeGraphRiceInt24(channels [][]int32, ids []uint16, rate float64) ([]byte, error) {
	return multichannel.EncodeGraphRiceInt24(channels, ids, rate)
}
func DecodeGraphRiceInt16Channel(data []byte, channelIndex, start, end int) ([]int16, error) {
	return multichannel.DecodeGraphRiceInt16Channel(data, channelIndex, start, end)
}
func DecodeGraphRiceInt24Channel(data []byte, channelIndex, start, end int) ([]int32, error) {
	return multichannel.DecodeGraphRiceInt24Channel(data, channelIndex, start, end)
}

// DecodeGraphRiceInt16Channels decodes [start,end) in requested channel-index
// order. Repeated indices have independent outputs. Parents are shared per frame.
func DecodeGraphRiceInt16Channels(data []byte, indices []int, start, end int) ([][]int16, error) {
	return multichannel.DecodeGraphRiceInt16Channels(data, indices, start, end)
}

// DecodeGraphRiceInt24Channels decodes [start,end) in requested channel-index
// order. Repeated indices have independent outputs. Parents are shared per frame.
func DecodeGraphRiceInt24Channels(data []byte, indices []int, start, end int) ([][]int32, error) {
	return multichannel.DecodeGraphRiceInt24Channels(data, indices, start, end)
}

// DecodeMCRiceInt16Channels shares reference decoding across the requested channels.
func DecodeMCRiceInt16Channels(data []byte, indices []int, start, end int) ([][]int16, error) {
	return multichannel.DecodeMCRiceInt16Channels(data, indices, start, end)
}

// DecodeMCRiceInt24Channels returns independently owned slices in request order.
func DecodeMCRiceInt24Channels(data []byte, indices []int, start, end int) ([][]int32, error) {
	return multichannel.DecodeMCRiceInt24Channels(data, indices, start, end)
}
