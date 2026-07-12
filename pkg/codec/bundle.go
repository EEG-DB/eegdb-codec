package codec

import "github.com/eegdb/eegdb-codec/internal/codec/format/flac"

// 多通道 FLAC bundle（MCFB，algo 0x14）的类型与函数转发。
// 实现位于 internal/codec/format/flac。
type BundleChannelDesc = flac.BundleChannelDesc
type MCFBHeader = flac.MCFBHeader

const BundleChannelDescSize = flac.BundleChannelDescSize

var (
	SerializeBundleChannelDesc = flac.SerializeBundleChannelDesc
	ParseBundleChannelDesc     = flac.ParseBundleChannelDesc
	EncodeMCFBInt16            = flac.EncodeMCFBInt16
	EncodeMCFBInt24            = flac.EncodeMCFBInt24
	ParseMCFB                  = flac.ParseMCFB
	DecodeMCFBInt16Channel     = flac.DecodeMCFBInt16Channel
	DecodeMCFBInt24Channel     = flac.DecodeMCFBInt24Channel
)
