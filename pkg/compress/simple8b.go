package compress

import (
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/simple8b"
	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

func EncodeInt64Samples(samples []int64) (payload []byte, algo uint8, err error) {
	return EncodeInt64SamplesWithCodec(samples, codec.BlockCodecBest)
}

func EncodeInt64SamplesWithCodec(samples []int64, blockCodec codec.BlockCodec) (payload []byte, algo uint8, err error) {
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
	switch wire.Algo(algo) {
	case wire.AlgoDeltaOfDeltaS8b:
		return simple8b.Decompress(payload, numSamples)
	case wire.AlgoLZ4, wire.AlgoZstd:
		inner, err := block.Unwrap(payload, wire.Algo(algo), block.DecodeLimit(numSamples, 12))
		if err != nil {
			return nil, err
		}
		return simple8b.Decompress(inner, numSamples)
	default:
		return nil, fmt.Errorf("unsupported int64 compression algo: %d", algo)
	}
}
