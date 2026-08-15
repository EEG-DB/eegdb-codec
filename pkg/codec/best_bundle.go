package codec

import "github.com/eegdb/eegdb-codec/internal/codec/strategy"

type BundleEncoding = strategy.BundleEncoding

var (
	EncodeBestBundleInt16 = strategy.EncodeBestBundleInt16
	EncodeBestBundleInt24 = strategy.EncodeBestBundleInt24
)
