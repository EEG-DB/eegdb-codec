package codec

import "github.com/eegdb/eegdb-codec/internal/codec/format/flac"

// Multi-channel FLAC bundle (MCFB, algo 0x14) public aliases.
//
// The implementation lives in internal/codec/format/flac, but these aliases
// keep callers on the public pkg/codec API. EEGDB uses this path when several
// channels should be encoded together instead of as independent single-channel
// chunks.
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
