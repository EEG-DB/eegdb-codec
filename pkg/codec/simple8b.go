package codec

import (
	"encoding/binary"
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/registry"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/simple8b"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// EncodeInt64Samples 用 delta-of-delta + Simple8b 压缩 int64，默认 Balanced 块压缩。
func EncodeInt64Samples(samples []int64) (payload []byte, algo wire.Algo, err error) {
	return EncodeInt64SamplesWithCodec(samples, BlockCodecBalanced)
}

// EncodeInt64SamplesWithCodec：信号层 Simple8b → 可选 LZ4/Zstd。
func EncodeInt64SamplesWithCodec(samples []int64, blockCodec BlockCodec) (payload []byte, algo wire.Algo, err error) {
	if len(samples) == 0 {
		return nil, 0, fmt.Errorf("empty int64 samples")
	}
	inner, err := simple8b.Compress(samples)
	if err != nil {
		return encodeInt64Raw(samples), wire.AlgoNone, nil
	}
	p, a, err := block.Wrap(inner, wire.AlgoDeltaOfDeltaS8b, internalBlockCodec(blockCodec))
	if err == nil && IsAdaptiveBlockCodec(blockCodec) {
		raw := encodeInt64Raw(samples)
		if len(raw) < len(p) {
			return raw, wire.AlgoNone, nil
		}
	}
	return p, a, err
}

func encodeInt64Raw(samples []int64) []byte {
	payload := make([]byte, len(samples)*8)
	for index, value := range samples {
		binary.LittleEndian.PutUint64(payload[index*8:], uint64(value))
	}
	return payload
}

// DecodeInt64Samples 按 algo 解压 int64。
func DecodeInt64Samples(payload []byte, algo wire.Algo, numSamples int) ([]int64, error) {
	return registry.DecodeInt64(algo, payload, numSamples)
}

// DecodeInt64SamplesRange returns only the samples in [start,end).
func DecodeInt64SamplesRange(payload []byte, algo wire.Algo, numSamples, start, end int) ([]int64, error) {
	return registry.DecodeInt64Range(algo, payload, numSamples, start, end)
}
