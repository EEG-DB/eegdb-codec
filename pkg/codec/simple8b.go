package codec

import (
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/registry"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/simple8b"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

func EncodeInt64Samples(samples []int64) (payload []byte, algo uint8, err error) {
	return EncodeInt64SamplesWithCodec(samples, BlockCodecBest)
}

func EncodeInt64SamplesWithCodec(samples []int64, blockCodec BlockCodec) (payload []byte, algo uint8, err error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("empty int64 samples")
	}
	inner, err := simple8b.Compress(samples)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoDeltaOfDeltaS8b, blockCodec)
	return p, uint8(a), err
}

func DecodeInt64Samples(payload []byte, algo uint8, numSamples int) ([]int64, error) {
	return registry.DecodeInt64(wire.Algo(algo), payload, numSamples)
}
