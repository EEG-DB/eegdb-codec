package strategy

import (
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/format/flac"
	"github.com/eegdb/eegdb-codec/internal/codec/format/wavpack"
	"github.com/eegdb/eegdb-codec/internal/codec/segment"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// pcmCandidate 是一次编码尝试的结果。
// BlockCodecBest 会收集多个 candidate，并用 payload 长度选择最小结果。
type pcmCandidate struct {
	payload []byte
	algo    wire.Algo
}

func pickSmallestCandidate(candidates []pcmCandidate) ([]byte, wire.Algo, error) {
	if len(candidates) == 0 {
		return nil, 0, fmt.Errorf("no compression candidate produced a payload")
	}
	best := candidates[0]
	for _, c := range candidates[1:] {
		if len(c.payload) < len(best.payload) {
			best = c
		}
	}
	return best.payload, best.algo, nil
}

// EncodeInt16 在启用的 int16 PCM 候选中选择 payload 最短的一种。
//
// 调用链：
// - BlockCodecLZ4/Zstd: Delta+BitPack 分段编码，再包一层块压缩
// - BlockCodecBest: 额外尝试 Predictive Rice、FLAC、WavPack
// - BlockCodecFLAC/WavPack: 直接走对应格式编码
//
// 返回的 wire.Algo 是最终解码路由号，调用方必须和 payload 一起保存。
func EncodeInt16(samples []int16, blockCodec block.BlockCodec, sampleRate float64) ([]byte, wire.Algo, error) {
	var candidates []pcmCandidate

	if blockCodec != block.BlockCodecFLAC && blockCodec != block.BlockCodecWavPack {
		segmentSize := segment.SamplesForRate(sampleRate)
		delta, err := deltabp.EncodeSegmentedInt16(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err := block.Wrap(delta, wire.AlgoDeltaBitPack, blockCodec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{p, a})
		predictive, err := deltabp.EncodePredictiveSegmentedInt16(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err = block.Wrap(predictive, wire.AlgoDeltaBitPack, blockCodec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{p, a})
		for _, predictor := range []uint8{deltabp.PredictPrevious, deltabp.PredictLinear} {
			residual, residualErr := deltabp.EncodeResidualSegmentedInt16(samples, segmentSize, predictor)
			if residualErr != nil {
				return nil, 0, residualErr
			}
			p, a, residualErr = block.Wrap(residual, wire.AlgoDeltaBitPack, blockCodec)
			if residualErr != nil {
				return nil, 0, residualErr
			}
			candidates = append(candidates, pcmCandidate{p, a})
		}
	}

	if blockCodec == block.BlockCodecBest {
		if p, err := rice.EncodePredictiveRiceInt16(samples); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoPredictiveRice})
		}
	}

	if blockCodec == block.BlockCodecFLAC || blockCodec == block.BlockCodecBest {
		if p, err := flac.EncodeInt16(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoFLAC})
		}
	}
	if blockCodec == block.BlockCodecWavPack || blockCodec == block.BlockCodecBest {
		if p, err := wavpack.EncodeInt16(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoWavPack})
		}
	}

	return pickSmallestCandidate(candidates)
}

// EncodeInt32 在启用的 int32 候选中选择 payload 最短的一种。
// EEGDB 的 INT24 在线协议和 SSTable 中用 int32 承载，编码策略与 int16 类似。
func EncodeInt32(samples []int32, blockCodec block.BlockCodec, sampleRate float64) ([]byte, wire.Algo, error) {
	var candidates []pcmCandidate

	if blockCodec != block.BlockCodecFLAC && blockCodec != block.BlockCodecWavPack {
		segmentSize := segment.SamplesForRate(sampleRate)
		delta, err := deltabp.EncodeSegmentedInt32(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err := block.Wrap(delta, wire.AlgoDeltaBitPack, blockCodec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{p, a})
		predictive, err := deltabp.EncodePredictiveSegmentedInt32(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err = block.Wrap(predictive, wire.AlgoDeltaBitPack, blockCodec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{p, a})
		for _, predictor := range []uint8{deltabp.PredictPrevious, deltabp.PredictLinear} {
			residual, residualErr := deltabp.EncodeResidualSegmentedInt32(samples, segmentSize, predictor)
			if residualErr != nil {
				return nil, 0, residualErr
			}
			p, a, residualErr = block.Wrap(residual, wire.AlgoDeltaBitPack, blockCodec)
			if residualErr != nil {
				return nil, 0, residualErr
			}
			candidates = append(candidates, pcmCandidate{p, a})
		}
	}

	if blockCodec == block.BlockCodecBest {
		if p, err := rice.EncodePredictiveRiceInt32(samples); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoPredictiveRice})
		}
	}

	if blockCodec == block.BlockCodecFLAC || blockCodec == block.BlockCodecBest {
		if p, err := flac.EncodeInt24(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoFLAC})
		}
	}
	if blockCodec == block.BlockCodecWavPack || blockCodec == block.BlockCodecBest {
		if p, err := wavpack.EncodeInt24(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoWavPack})
		}
	}

	return pickSmallestCandidate(candidates)
}
