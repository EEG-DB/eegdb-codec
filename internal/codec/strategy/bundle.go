package strategy

import (
	"sort"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/format/flac"
	"github.com/eegdb/eegdb-codec/internal/codec/multichannel"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// BundleEncoding is the winning multi-channel candidate. Used is false when
// separate per-channel payloads are no larger than every eligible bundle.
type BundleEncoding struct {
	Payload []byte
	Algo    wire.Algo
	Used    bool
}

// EncodeBestBundleInt16 applies the same Best policy used by scalar encoders
// to an aligned int16 channel group. maxEncodedBytes includes the bundle
// payload and one BundleChannelDesc per channel, but excludes storage headers.
func EncodeBestBundleInt16(channels [][]int16, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int) (BundleEncoding, error) {
	return encodeBestBundleInt16WithPolicy(channels, ids, sampleRate, policy, preferred, reuse, maxEncodedBytes, BestPolicySmallest)
}

func encodeBestBundleInt16WithPolicy(channels [][]int16, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int, bestPolicy BestPolicy) (BundleEncoding, error) {
	return chooseBundle(policy, preferred, reuse, len(ids), maxEncodedBytes, bestPolicy,
		func(algo wire.Algo) ([]byte, error) { return encodeBundleInt16(channels, ids, sampleRate, algo) })
}

// EncodeBestBundleInt24 is the int24-host equivalent of EncodeBestBundleInt16.
func EncodeBestBundleInt24(channels [][]int32, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int) (BundleEncoding, error) {
	return encodeBestBundleInt24WithPolicy(channels, ids, sampleRate, policy, preferred, reuse, maxEncodedBytes, BestPolicySmallest)
}

func encodeBestBundleInt24WithPolicy(channels [][]int32, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int, bestPolicy BestPolicy) (BundleEncoding, error) {
	return chooseBundle(policy, preferred, reuse, len(ids), maxEncodedBytes, bestPolicy,
		func(algo wire.Algo) ([]byte, error) { return encodeBundleInt24(channels, ids, sampleRate, algo) })
}

func encodeBundleInt16(channels [][]int16, ids []uint16, sampleRate float64, algo wire.Algo) ([]byte, error) {
	switch algo {
	case wire.AlgoMultiChannelFLAC:
		return flac.EncodeMCFBInt16(channels, ids, sampleRate)
	case wire.AlgoMultiChannelRice:
		return multichannel.EncodeMCRiceInt16(channels, ids, sampleRate)
	case wire.AlgoGraphRice:
		return multichannel.EncodeGraphRiceInt16(channels, ids, sampleRate)
	default:
		return nil, nil
	}
}

func encodeBundleInt24(channels [][]int32, ids []uint16, sampleRate float64, algo wire.Algo) ([]byte, error) {
	switch algo {
	case wire.AlgoMultiChannelFLAC:
		return flac.EncodeMCFBInt24(channels, ids, sampleRate)
	case wire.AlgoMultiChannelRice:
		return multichannel.EncodeMCRiceInt24(channels, ids, sampleRate)
	case wire.AlgoGraphRice:
		return multichannel.EncodeGraphRiceInt24(channels, ids, sampleRate)
	default:
		return nil, nil
	}
}

func chooseBundle(policy block.BlockCodec, preferred wire.Algo, reuse bool, channelCount, maxEncodedBytes int, bestPolicy BestPolicy, encode func(wire.Algo) ([]byte, error)) (BundleEncoding, error) {
	if channelCount < 2 || maxEncodedBytes <= channelCount*flac.BundleChannelDescSize {
		return BundleEncoding{}, nil
	}
	algorithms := []wire.Algo{wire.AlgoMultiChannelFLAC}
	if policy == block.BlockCodecBest {
		if reuse {
			if preferred == wire.AlgoNone {
				return BundleEncoding{}, nil
			}
			algorithms = []wire.Algo{preferred}
		} else {
			algorithms = append(algorithms, wire.AlgoMultiChannelRice, wire.AlgoGraphRice)
		}
	} else if policy != block.BlockCodecFLAC {
		return BundleEncoding{}, nil
	}

	candidates := make([]BundleEncoding, 0, len(algorithms))
	for _, algo := range algorithms {
		payload, err := encode(algo)
		if err != nil {
			if reuse {
				return chooseBundle(policy, wire.AlgoNone, false, channelCount, maxEncodedBytes, bestPolicy, encode)
			}
			continue
		}
		encodedBytes := len(payload) + channelCount*flac.BundleChannelDescSize
		if len(payload) > 0 && encodedBytes < maxEncodedBytes {
			candidates = append(candidates, BundleEncoding{Payload: payload, Algo: algo, Used: true})
		}
	}
	if len(candidates) == 0 {
		return BundleEncoding{}, nil
	}
	if bestPolicy == BestPolicyBalanced {
		sort.SliceStable(candidates, func(i, j int) bool { return candidateCost(candidates[i].Algo) < candidateCost(candidates[j].Algo) })
		best := candidates[0]
		for _, candidate := range candidates[1:] {
			if worthwhileUpgrade(len(best.Payload), len(candidate.Payload)) {
				best = candidate
			}
		}
		if !worthwhileUpgrade(maxEncodedBytes, len(best.Payload)+channelCount*flac.BundleChannelDescSize) {
			return BundleEncoding{}, nil
		}
		return best, nil
	}
	sort.SliceStable(candidates, func(i, j int) bool { return len(candidates[i].Payload) < len(candidates[j].Payload) })
	return candidates[0], nil
}
