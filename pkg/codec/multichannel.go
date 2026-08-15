package codec

import "github.com/eegdb/eegdb-codec/internal/codec/multichannel"

type MCRiceHeader = multichannel.MCRiceHeader
type GraphRiceHeader = multichannel.GraphRiceHeader

var (
	EncodeMCRiceInt16           = multichannel.EncodeMCRiceInt16
	EncodeMCRiceInt24           = multichannel.EncodeMCRiceInt24
	ParseMCRice                 = multichannel.ParseMCRice
	DecodeMCRiceInt16Channel    = multichannel.DecodeMCRiceInt16Channel
	DecodeMCRiceInt24Channel    = multichannel.DecodeMCRiceInt24Channel
	EncodeGraphRiceInt16        = multichannel.EncodeGraphRiceInt16
	EncodeGraphRiceInt24        = multichannel.EncodeGraphRiceInt24
	DecodeGraphRiceInt16Channel = multichannel.DecodeGraphRiceInt16Channel
	DecodeGraphRiceInt24Channel = multichannel.DecodeGraphRiceInt24Channel
)
