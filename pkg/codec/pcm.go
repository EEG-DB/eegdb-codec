package codec

import (
	"github.com/EEG-DB/eegdb-codec/internal/codec/registry"
	"github.com/EEG-DB/eegdb-codec/internal/codec/strategy"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// EncodeInt16Samples 压缩 int16 采样：默认 Balanced（画像估算后只编码入选方案）。
// 返回的 algo 需与 payload 一并持久化，解码时传入。
func EncodeInt16Samples(samples []int16) (payload []byte, algo wire.Algo, err error) {
	return EncodeInt16SamplesWithCodec(samples, BlockCodecBalanced, 0, wire.DefaultSegmentDurationSec)
}

// EncodeInt16SamplesWithCodec 压缩 int16（对应线协议 0x01/0x10/0x11/0x12/0x13/0x17 等）。
// sampleRate 用于计算分段窗口（段时长秒 × 采样率）；传 0 则用 fallback 段长。
func EncodeInt16SamplesWithCodec(samples []int16, blockCodec BlockCodec, sampleRate, segmentDurationSec float64) (payload []byte, algo wire.Algo, err error) {
	p, a, err := strategy.EncodeInt16(samples, internalBlockCodec(blockCodec), sampleRate, segmentDurationSec)
	return p, a, err
}

// EncodeInt16SamplesPreferred forces an algorithm selected for an earlier
// block. Prefer AdaptiveSelector when current-block replanning is required.
func EncodeInt16SamplesPreferred(samples []int16, preferred wire.Algo, sampleRate, segmentDurationSec float64) (payload []byte, algo wire.Algo, err error) {
	return strategy.EncodeInt16Preferred(samples, preferred, sampleRate, segmentDurationSec)
}

// DecodeInt16Samples 按 algo 解压整段 int16 chunk。
func DecodeInt16Samples(payload []byte, algo wire.Algo, numSamples int) ([]int16, error) {
	return DecodeInt16SamplesRange(payload, algo, numSamples, 0, numSamples)
}

// DecodeInt16SamplesRange 只解压 [start, end) 区间，便于按时间窗随机读。
// numSamples 是该 chunk 的总采样数（不是 end-start）。
func DecodeInt16SamplesRange(payload []byte, algo wire.Algo, numSamples, start, end int) ([]int16, error) {
	return registry.DecodeInt16Range(algo, payload, numSamples, start, end)
}

// EncodeInt32Samples 压缩 int32 采样（线协议 INT24 存储）。默认 Balanced。
func EncodeInt32Samples(samples []int32) (payload []byte, algo wire.Algo, err error) {
	return EncodeInt32SamplesWithCodec(samples, BlockCodecBalanced, 0, wire.DefaultSegmentDurationSec)
}

// EncodeInt32SamplesWithCodec 压缩 INT24 线协议用的 int32 宿主采样。
func EncodeInt32SamplesWithCodec(samples []int32, blockCodec BlockCodec, sampleRate, segmentDurationSec float64) (payload []byte, algo wire.Algo, err error) {
	p, a, err := strategy.EncodeInt32(samples, internalBlockCodec(blockCodec), sampleRate, segmentDurationSec)
	return p, a, err
}

// EncodeInt32SamplesPreferred reuses a selected lossless INT24-host encoder.
func EncodeInt32SamplesPreferred(samples []int32, preferred wire.Algo, sampleRate, segmentDurationSec float64) (payload []byte, algo wire.Algo, err error) {
	return strategy.EncodeInt32Preferred(samples, preferred, sampleRate, segmentDurationSec)
}

// DecodeInt32Samples 按 algo 解压整段 int32 chunk。
func DecodeInt32Samples(payload []byte, algo wire.Algo, numSamples int) ([]int32, error) {
	return DecodeInt32SamplesRange(payload, algo, numSamples, 0, numSamples)
}

// DecodeInt32SamplesRange 只解压 [start, end) 区间。
func DecodeInt32SamplesRange(payload []byte, algo wire.Algo, numSamples, start, end int) ([]int32, error) {
	return registry.DecodeInt32Range(algo, payload, numSamples, start, end)
}
