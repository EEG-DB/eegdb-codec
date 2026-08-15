package codec

import (
	"github.com/eegdb/eegdb-codec/internal/codec/strategy"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

type BundleEncoding struct {
	Payload []byte
	Algo    wire.Algo
	Used    bool
}

func EncodeBestBundleInt16(channels [][]int16, ids []uint16, rate float64, policy BlockCodec, preferred wire.Algo, reuse bool, maxBytes int) (BundleEncoding, error) {
	result, err := strategy.EncodeBestBundleInt16(channels, ids, rate, internalBlockCodec(policy), preferred, reuse, maxBytes)
	return publicBundleEncoding(result), err
}
func EncodeBestBundleInt24(channels [][]int32, ids []uint16, rate float64, policy BlockCodec, preferred wire.Algo, reuse bool, maxBytes int) (BundleEncoding, error) {
	result, err := strategy.EncodeBestBundleInt24(channels, ids, rate, internalBlockCodec(policy), preferred, reuse, maxBytes)
	return publicBundleEncoding(result), err
}

func publicBundleEncoding(result strategy.BundleEncoding) BundleEncoding {
	return BundleEncoding{Payload: result.Payload, Algo: result.Algo, Used: result.Used}
}
