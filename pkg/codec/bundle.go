package codec

import "github.com/EEG-DB/eegdb-codec/internal/codec/format/flac"

// Multi-channel FLAC bundle (MCFB, algo 0x14) public aliases.
//
// The implementation lives in internal/codec/format/flac, but these aliases
// keep callers on the public pkg/codec API. EEGDB uses this path when several
// channels should be encoded together instead of as independent single-channel
// chunks.
type BundleChannelDesc struct {
	ChannelIndex     uint16
	Reserved         uint16
	BundleDataOffset uint32
}

type MCFBHeader struct {
	BitsPerSample uint8
	ChannelIDs    []uint16
	SampleRate    uint32
	NumSamples    uint32
	FLACData      []byte
}

const BundleChannelDescSize = flac.BundleChannelDescSize

func SerializeBundleChannelDesc(desc BundleChannelDesc) []byte {
	return flac.SerializeBundleChannelDesc(flac.BundleChannelDesc{ChannelIndex: desc.ChannelIndex, Reserved: desc.Reserved, BundleDataOffset: desc.BundleDataOffset})
}
func ParseBundleChannelDesc(data []byte) (BundleChannelDesc, error) {
	desc, err := flac.ParseBundleChannelDesc(data)
	return BundleChannelDesc{ChannelIndex: desc.ChannelIndex, Reserved: desc.Reserved, BundleDataOffset: desc.BundleDataOffset}, err
}
func EncodeMCFBInt16(channels [][]int16, ids []uint16, rate float64) ([]byte, error) {
	return flac.EncodeMCFBInt16(channels, ids, rate)
}
func EncodeMCFBInt24(channels [][]int32, ids []uint16, rate float64) ([]byte, error) {
	return flac.EncodeMCFBInt24(channels, ids, rate)
}
func ParseMCFB(data []byte) (MCFBHeader, error) {
	h, err := flac.ParseMCFB(data)
	return MCFBHeader{BitsPerSample: h.BitsPerSample, ChannelIDs: h.ChannelIDs, SampleRate: h.SampleRate, NumSamples: h.NumSamples, FLACData: h.FLACData}, err
}
func DecodeMCFBInt16Channel(data []byte, channelIndex, start, end int) ([]int16, error) {
	return flac.DecodeMCFBInt16Channel(data, channelIndex, start, end)
}
func DecodeMCFBInt24Channel(data []byte, channelIndex, start, end int) ([]int32, error) {
	return flac.DecodeMCFBInt24Channel(data, channelIndex, start, end)
}
