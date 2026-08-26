package strategy

import (
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/format/flac"
	"github.com/eegdb/eegdb-codec/internal/codec/format/wavpack"
	"github.com/eegdb/eegdb-codec/internal/codec/segment"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/adaptivepcm"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/framebp"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/raw"
	"github.com/eegdb/eegdb-codec/internal/codec/signal/rice"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// pcmCandidate 是一次编码尝试的结果。
// BlockCodecBest 会收集多个 candidate，并用 payload 长度选择最小结果。
type pcmCandidate struct {
	payload []byte
	algo    wire.Algo
}

type indexedPCMCandidate struct {
	index     int
	candidate pcmCandidate
	err       error
}

type bestPCMResult struct {
	payload       []byte
	algo          wire.Algo
	winnerBytes   int
	runnerUpBytes int
}

func runBestCandidates(jobs []func() ([]byte, wire.Algo, error)) (bestPCMResult, error) {
	results := make(chan indexedPCMCandidate, len(jobs))
	for i, job := range jobs {
		go func(index int, encode func() ([]byte, wire.Algo, error)) {
			payload, algo, err := encode()
			results <- indexedPCMCandidate{index: index, candidate: pcmCandidate{payload: payload, algo: algo}, err: err}
		}(i, job)
	}
	ordered := make([]indexedPCMCandidate, len(jobs))
	for range jobs {
		result := <-results
		ordered[result.index] = result
	}
	candidates := make([]pcmCandidate, 0, len(ordered))
	var firstErr error
	for _, result := range ordered {
		if result.err == nil {
			candidates = append(candidates, result.candidate)
		} else if firstErr == nil {
			firstErr = result.err
		}
	}
	if len(candidates) == 0 && firstErr != nil {
		return bestPCMResult{}, firstErr
	}
	best, runnerUp, err := pickBestCandidates(candidates)
	if err != nil {
		return bestPCMResult{}, err
	}
	return bestPCMResult{payload: best.payload, algo: best.algo, winnerBytes: len(best.payload), runnerUpBytes: len(runnerUp.payload)}, nil
}

func encodeInt16Best(samples []int16, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	result, err := encodeInt16BestDetailed(samples, sampleRate, segmentDurationSec)
	return result.payload, result.algo, err
}

func encodeInt16BestDetailed(samples []int16, sampleRate, segmentDurationSec float64) (bestPCMResult, error) {
	return runBestCandidates([]func() ([]byte, wire.Algo, error){
		func() ([]byte, wire.Algo, error) {
			return raw.EncodeInt16(samples), wire.AlgoNone, nil
		},
		func() ([]byte, wire.Algo, error) {
			segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
			delta, err := deltabp.EncodeSegmentedInt16(samples, segmentSize)
			if err != nil {
				return nil, 0, err
			}
			return block.Wrap(delta, wire.AlgoDeltaBitPack, block.BlockCodecBest)
		},
		func() ([]byte, wire.Algo, error) {
			payload, err := rice.EncodePredictiveRiceInt16(samples)
			return payload, wire.AlgoPredictiveRice, err
		},
		func() ([]byte, wire.Algo, error) {
			payload, err := flac.EncodeInt16(samples, sampleRate)
			return payload, wire.AlgoFLAC, err
		},
		func() ([]byte, wire.Algo, error) {
			payload, err := wavpack.EncodeInt16(samples, sampleRate)
			return payload, wire.AlgoWavPack, err
		},
		func() ([]byte, wire.Algo, error) {
			payload, err := adaptivepcm.EncodeInt16(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
			return payload, wire.AlgoAdaptivePCM, err
		},
	})
}

func encodeInt32Best(samples []int32, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	result, err := encodeInt32BestDetailed(samples, sampleRate, segmentDurationSec)
	return result.payload, result.algo, err
}

func encodeInt32BestDetailed(samples []int32, sampleRate, segmentDurationSec float64) (bestPCMResult, error) {
	return runBestCandidates([]func() ([]byte, wire.Algo, error){
		func() ([]byte, wire.Algo, error) {
			payload, err := raw.EncodeInt24(samples)
			return payload, wire.AlgoNone, err
		},
		func() ([]byte, wire.Algo, error) {
			segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
			delta, err := deltabp.EncodeSegmentedInt32(samples, segmentSize)
			if err != nil {
				return nil, 0, err
			}
			return block.Wrap(delta, wire.AlgoDeltaBitPack, block.BlockCodecBest)
		},
		func() ([]byte, wire.Algo, error) {
			payload, err := rice.EncodePredictiveRiceInt32(samples)
			return payload, wire.AlgoPredictiveRice, err
		},
		func() ([]byte, wire.Algo, error) {
			payload, err := flac.EncodeInt24(samples, sampleRate)
			return payload, wire.AlgoFLAC, err
		},
		func() ([]byte, wire.Algo, error) {
			payload, err := wavpack.EncodeInt24(samples, sampleRate)
			return payload, wire.AlgoWavPack, err
		},
		func() ([]byte, wire.Algo, error) {
			payload, err := adaptivepcm.EncodeInt32(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
			return payload, wire.AlgoAdaptivePCM, err
		},
		func() ([]byte, wire.Algo, error) {
			payload, err := framebp.FrameBitPackCompressInt32(samples)
			return payload, wire.AlgoFrameBitPack, err
		},
	})
}

// EncodeInt16Preferred encodes with a previously selected algorithm. It is
// used by storage writers that periodically run the exhaustive selector and
// reuse its winner while the signal profile remains stable.
func EncodeInt16Preferred(samples []int16, preferred wire.Algo, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	switch preferred {
	case wire.AlgoNone:
		return raw.EncodeInt16(samples), wire.AlgoNone, nil
	case wire.AlgoDeltaBitPack:
		payload, err := deltabp.EncodeSegmentedInt16(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoDeltaBitPack, err
	case wire.AlgoLZ4:
		return EncodeInt16(samples, block.BlockCodecLZ4, sampleRate, segmentDurationSec)
	case wire.AlgoZstd:
		return EncodeInt16(samples, block.BlockCodecZstd, sampleRate, segmentDurationSec)
	case wire.AlgoPredictiveRice:
		payload, err := rice.EncodePredictiveRiceInt16(samples)
		return payload, wire.AlgoPredictiveRice, err
	case wire.AlgoFLAC:
		payload, err := flac.EncodeInt16(samples, sampleRate)
		return payload, wire.AlgoFLAC, err
	case wire.AlgoWavPack:
		payload, err := wavpack.EncodeInt16(samples, sampleRate)
		return payload, wire.AlgoWavPack, err
	case wire.AlgoAdaptivePCM:
		payload, err := adaptivepcm.EncodeInt16(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoAdaptivePCM, err
	default:
		return nil, 0, fmt.Errorf("unsupported preferred int16 algorithm %s", preferred)
	}
}

// EncodeInt32Preferred is the INT24-host equivalent of EncodeInt16Preferred.
func EncodeInt32Preferred(samples []int32, preferred wire.Algo, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	switch preferred {
	case wire.AlgoNone:
		payload, err := raw.EncodeInt24(samples)
		return payload, wire.AlgoNone, err
	case wire.AlgoDeltaBitPack:
		payload, err := deltabp.EncodeSegmentedInt32(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoDeltaBitPack, err
	case wire.AlgoLZ4:
		return EncodeInt32(samples, block.BlockCodecLZ4, sampleRate, segmentDurationSec)
	case wire.AlgoZstd:
		return EncodeInt32(samples, block.BlockCodecZstd, sampleRate, segmentDurationSec)
	case wire.AlgoPredictiveRice:
		payload, err := rice.EncodePredictiveRiceInt32(samples)
		return payload, wire.AlgoPredictiveRice, err
	case wire.AlgoFLAC:
		payload, err := flac.EncodeInt24(samples, sampleRate)
		return payload, wire.AlgoFLAC, err
	case wire.AlgoWavPack:
		payload, err := wavpack.EncodeInt24(samples, sampleRate)
		return payload, wire.AlgoWavPack, err
	case wire.AlgoAdaptivePCM:
		payload, err := adaptivepcm.EncodeInt32(samples, segment.SamplesForRate(sampleRate, segmentDurationSec))
		return payload, wire.AlgoAdaptivePCM, err
	case wire.AlgoFrameBitPack:
		payload, err := framebp.FrameBitPackCompressInt32(samples)
		return payload, wire.AlgoFrameBitPack, err
	default:
		return nil, 0, fmt.Errorf("unsupported preferred int32 algorithm %s", preferred)
	}
}

func pickSmallestCandidate(candidates []pcmCandidate) ([]byte, wire.Algo, error) {
	best, _, err := pickBestCandidates(candidates)
	return best.payload, best.algo, err
}

func pickBestCandidates(candidates []pcmCandidate) (pcmCandidate, pcmCandidate, error) {
	if len(candidates) == 0 {
		return pcmCandidate{}, pcmCandidate{}, fmt.Errorf("no compression candidate produced a payload")
	}
	best := candidates[0]
	runnerUp := candidates[0]
	for _, c := range candidates[1:] {
		if len(c.payload) < len(best.payload) {
			runnerUp, best = best, c
		} else if runnerUp.algo == best.algo || len(c.payload) < len(runnerUp.payload) {
			runnerUp = c
		}
	}
	return best, runnerUp, nil
}

// EncodeInt16 在启用的 int16 PCM 候选中选择 payload 最短的一种。
//
// 调用链：
// - BlockCodecLZ4/Zstd: Delta+BitPack 分段编码，再包一层块压缩
// - BlockCodecBest: 额外尝试 Predictive Rice、FLAC、WavPack
// - BlockCodecFLAC/WavPack: 直接走对应格式编码
//
// 返回的 wire.Algo 是最终解码路由号，调用方必须和 payload 一起保存。
func EncodeInt16(samples []int16, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	if blockCodec == block.BlockCodecBest {
		return encodeInt16Best(samples, sampleRate, segmentDurationSec)
	}
	var candidates []pcmCandidate

	if blockCodec != block.BlockCodecFLAC && blockCodec != block.BlockCodecWavPack {
		segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
		delta, err := deltabp.EncodeSegmentedInt16(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err := block.Wrap(delta, wire.AlgoDeltaBitPack, blockCodec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{p, a})
	}

	if blockCodec == block.BlockCodecFLAC {
		if p, err := flac.EncodeInt16(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoFLAC})
		}
	}
	if blockCodec == block.BlockCodecWavPack {
		if p, err := wavpack.EncodeInt16(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoWavPack})
		}
	}

	return pickSmallestCandidate(candidates)
}

// EncodeInt32 在启用的 int32 候选中选择 payload 最短的一种。
// EEGDB 的 INT24 在线协议和 SSTable 中用 int32 承载，编码策略与 int16 类似。
func EncodeInt32(samples []int32, blockCodec block.BlockCodec, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	if blockCodec == block.BlockCodecBest {
		return encodeInt32Best(samples, sampleRate, segmentDurationSec)
	}
	var candidates []pcmCandidate

	if blockCodec != block.BlockCodecFLAC && blockCodec != block.BlockCodecWavPack {
		segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
		delta, err := deltabp.EncodeSegmentedInt32(samples, segmentSize)
		if err != nil {
			return nil, 0, err
		}
		p, a, err := block.Wrap(delta, wire.AlgoDeltaBitPack, blockCodec)
		if err != nil {
			return nil, 0, err
		}
		candidates = append(candidates, pcmCandidate{p, a})
	}

	if blockCodec == block.BlockCodecFLAC {
		if p, err := flac.EncodeInt24(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoFLAC})
		}
	}
	if blockCodec == block.BlockCodecWavPack {
		if p, err := wavpack.EncodeInt24(samples, sampleRate); err == nil {
			candidates = append(candidates, pcmCandidate{p, wire.AlgoWavPack})
		}
	}

	return pickSmallestCandidate(candidates)
}
