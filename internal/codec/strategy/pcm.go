package strategy

import (
	"fmt"
	"sort"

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
type pcmCandidate struct {
	payload []byte
	algo    wire.Algo
}

type bestPCMResult struct {
	payload       []byte
	algo          wire.Algo
	winnerBytes   int
	runnerUpBytes int
}

func encodeInt16Best(samples []int16, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	result, err := encodeInt16BestDetailed(samples, sampleRate, segmentDurationSec)
	return result.payload, result.algo, err
}

func encodeInt16BestDetailed(samples []int16, sampleRate, segmentDurationSec float64) (bestPCMResult, error) {
	return encodeInt16BestDetailedWithOptions(samples, sampleRate, segmentDurationSec, BestPolicySmallest, 0)
}

func encodeInt16BestDetailedWithOptions(samples []int16, sampleRate, segmentDurationSec float64, policy BestPolicy, maxConcurrency int) (bestPCMResult, error) {
	return encodeInt16BestEstimated(samples, sampleRate, segmentDurationSec, profileValues(samples, segment.SamplesForRate(sampleRate, segmentDurationSec)), policy, wire.AlgoNone)
}

func encodeInt32Best(samples []int32, sampleRate, segmentDurationSec float64) ([]byte, wire.Algo, error) {
	result, err := encodeInt32BestDetailed(samples, sampleRate, segmentDurationSec)
	return result.payload, result.algo, err
}

func encodeInt32BestDetailed(samples []int32, sampleRate, segmentDurationSec float64) (bestPCMResult, error) {
	return encodeInt32BestDetailedWithOptions(samples, sampleRate, segmentDurationSec, BestPolicySmallest, 0)
}

func encodeInt32BestDetailedWithOptions(samples []int32, sampleRate, segmentDurationSec float64, policy BestPolicy, maxConcurrency int) (bestPCMResult, error) {
	return encodeInt32BestEstimated(samples, sampleRate, segmentDurationSec, profileValues(samples, segment.SamplesForRate(sampleRate, segmentDurationSec)), policy, wire.AlgoNone)
}

type estimatedPCMPlan struct {
	payloadEstimate
	encode func() ([]byte, wire.Algo, error)
}

func encodeInt16BestEstimated(samples []int16, sampleRate, segmentDurationSec float64, profile signalProfile, policy BestPolicy, preferred wire.Algo) (bestPCMResult, error) {
	segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
	estimates := estimateInt16Candidates(profile, len(samples), segmentSize)
	plans := make([]estimatedPCMPlan, 0, len(estimates))
	for _, estimate := range estimates {
		plan := estimatedPCMPlan{payloadEstimate: estimate}
		switch estimate.algo {
		case wire.AlgoNone:
			plan.encode = func() ([]byte, wire.Algo, error) { return raw.EncodeInt16(samples), wire.AlgoNone, nil }
		case wire.AlgoDeltaBitPack:
			plan.encode = func() ([]byte, wire.Algo, error) {
				delta, err := deltabp.EncodeSegmentedInt16(samples, segmentSize)
				if err != nil {
					return nil, 0, err
				}
				return block.Wrap(delta, wire.AlgoDeltaBitPack, block.BlockCodecBest)
			}
		case wire.AlgoPredictiveRice:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := rice.EncodePredictiveRiceInt16(samples)
				return payload, wire.AlgoPredictiveRice, err
			}
		case wire.AlgoFLAC:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := flac.EncodeInt16(samples, sampleRate)
				return payload, wire.AlgoFLAC, err
			}
		case wire.AlgoWavPack:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := wavpack.EncodeInt16(samples, sampleRate)
				return payload, wire.AlgoWavPack, err
			}
		case wire.AlgoAdaptivePCM:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := adaptivepcm.EncodeInt16(samples, segmentSize)
				return payload, wire.AlgoAdaptivePCM, err
			}
		}
		if plan.encode != nil {
			plans = append(plans, plan)
		}
	}
	return encodeEstimatedPCMPlans(plans, policy, preferred)
}

func encodeInt32BestEstimated(samples []int32, sampleRate, segmentDurationSec float64, profile signalProfile, policy BestPolicy, preferred wire.Algo) (bestPCMResult, error) {
	segmentSize := segment.SamplesForRate(sampleRate, segmentDurationSec)
	estimates := estimateInt32Candidates(profile, len(samples), segmentSize)
	plans := make([]estimatedPCMPlan, 0, len(estimates))
	for _, estimate := range estimates {
		plan := estimatedPCMPlan{payloadEstimate: estimate}
		switch estimate.algo {
		case wire.AlgoNone:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := raw.EncodeInt24(samples)
				return payload, wire.AlgoNone, err
			}
		case wire.AlgoDeltaBitPack:
			plan.encode = func() ([]byte, wire.Algo, error) {
				delta, err := deltabp.EncodeSegmentedInt32(samples, segmentSize)
				if err != nil {
					return nil, 0, err
				}
				return block.Wrap(delta, wire.AlgoDeltaBitPack, block.BlockCodecBest)
			}
		case wire.AlgoPredictiveRice:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := rice.EncodePredictiveRiceInt32(samples)
				return payload, wire.AlgoPredictiveRice, err
			}
		case wire.AlgoFLAC:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := flac.EncodeInt24(samples, sampleRate)
				return payload, wire.AlgoFLAC, err
			}
		case wire.AlgoWavPack:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := wavpack.EncodeInt24(samples, sampleRate)
				return payload, wire.AlgoWavPack, err
			}
		case wire.AlgoAdaptivePCM:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := adaptivepcm.EncodeInt32(samples, segmentSize)
				return payload, wire.AlgoAdaptivePCM, err
			}
		case wire.AlgoFrameBitPack:
			plan.encode = func() ([]byte, wire.Algo, error) {
				payload, err := framebp.FrameBitPackCompressInt32(samples)
				return payload, wire.AlgoFrameBitPack, err
			}
		}
		if plan.encode != nil {
			plans = append(plans, plan)
		}
	}
	return encodeEstimatedPCMPlans(plans, policy, preferred)
}

func encodeEstimatedPCMPlans(plans []estimatedPCMPlan, policy BestPolicy, preferred wire.Algo) (bestPCMResult, error) {
	if len(plans) == 0 {
		return bestPCMResult{}, fmt.Errorf("no compression candidate available")
	}
	estimates := make([]payloadEstimate, len(plans))
	byAlgorithm := make(map[wire.Algo]estimatedPCMPlan, len(plans))
	for i, plan := range plans {
		estimates[i] = plan.payloadEstimate
		byAlgorithm[plan.algo] = plan
	}
	ranked := rankPayloadEstimates(estimates, policy, preferred)
	var firstErr error
	for index, estimate := range ranked {
		plan := byAlgorithm[estimate.algo]
		payload, algo, err := plan.encode()
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		runnerUpBytes := estimate.bytes
		if len(ranked) > 1 {
			runnerUpBytes = ranked[(index+1)%len(ranked)].bytes
		}
		if estimate.algo != wire.AlgoNone {
			rawPlan, ok := byAlgorithm[wire.AlgoNone]
			if ok && len(payload) >= rawPlan.bytes {
				rawPayload, rawAlgo, rawErr := rawPlan.encode()
				if rawErr == nil {
					return bestPCMResult{payload: rawPayload, algo: rawAlgo, winnerBytes: len(rawPayload), runnerUpBytes: len(payload)}, nil
				}
			}
		}
		return bestPCMResult{payload: payload, algo: algo, winnerBytes: len(payload), runnerUpBytes: runnerUpBytes}, nil
	}
	if firstErr != nil {
		return bestPCMResult{}, firstErr
	}
	return bestPCMResult{}, fmt.Errorf("no compression candidate produced a payload")
}

// EncodeInt16Preferred forces a previously selected algorithm. New storage
// writers should use AdaptiveSelector so each segment is planned from its own
// profile and the previous winner is only a tie-break hint.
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
	best, _, err := pickBestCandidates(candidates, BestPolicySmallest)
	return best.payload, best.algo, err
}

func pickBestCandidates(candidates []pcmCandidate, policy BestPolicy) (pcmCandidate, pcmCandidate, error) {
	if len(candidates) == 0 {
		return pcmCandidate{}, pcmCandidate{}, fmt.Errorf("no compression candidate produced a payload")
	}
	ordered := append([]pcmCandidate(nil), candidates...)
	if policy == BestPolicyBalanced {
		sort.SliceStable(ordered, func(i, j int) bool {
			left, right := candidateCost(ordered[i].algo), candidateCost(ordered[j].algo)
			if left == right {
				return len(ordered[i].payload) < len(ordered[j].payload)
			}
			return left < right
		})
	} else {
		sort.SliceStable(ordered, func(i, j int) bool { return len(ordered[i].payload) < len(ordered[j].payload) })
	}
	best := ordered[0]
	if policy == BestPolicyBalanced {
		for _, candidate := range ordered[1:] {
			if worthwhileUpgrade(len(best.payload), len(candidate.payload)) {
				best = candidate
			}
		}
	}
	runnerUp := best
	for _, candidate := range candidates {
		if candidate.algo != best.algo && (runnerUp.algo == best.algo || len(candidate.payload) < len(runnerUp.payload)) {
			runnerUp = candidate
		}
	}
	return best, runnerUp, nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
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
