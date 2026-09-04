package strategy

import (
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
	profile := profileBundle(channels)
	return encodeBestBundleInt16WithProfile(channels, ids, sampleRate, policy, preferred, maxEncodedBytes, bestPolicy, profile)
}

func encodeBestBundleInt16WithProfile(channels [][]int16, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, maxEncodedBytes int, bestPolicy BestPolicy, profile signalProfile) (BundleEncoding, error) {
	if len(channels) == 0 {
		return BundleEncoding{}, nil
	}
	estimates := estimateBundleCandidates(profile, len(ids), len(channels[0]), maxEncodedBytes, sampleRate, policy == block.BlockCodecBest || policy == block.BlockCodecFLAC)
	return chooseBundle(policy, preferred, len(ids), maxEncodedBytes, bestPolicy, estimates,
		func(algo wire.Algo) ([]byte, error) { return encodeBundleInt16(channels, ids, sampleRate, algo) })
}

// EncodeBestBundleInt24 is the int24-host equivalent of EncodeBestBundleInt16.
func EncodeBestBundleInt24(channels [][]int32, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int) (BundleEncoding, error) {
	return encodeBestBundleInt24WithPolicy(channels, ids, sampleRate, policy, preferred, reuse, maxEncodedBytes, BestPolicySmallest)
}

func encodeBestBundleInt24WithPolicy(channels [][]int32, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int, bestPolicy BestPolicy) (BundleEncoding, error) {
	profile := profileBundle(channels)
	return encodeBestBundleInt24WithProfile(channels, ids, sampleRate, policy, preferred, maxEncodedBytes, bestPolicy, profile)
}

func encodeBestBundleInt24WithProfile(channels [][]int32, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, maxEncodedBytes int, bestPolicy BestPolicy, profile signalProfile) (BundleEncoding, error) {
	if len(channels) == 0 {
		return BundleEncoding{}, nil
	}
	estimates := estimateBundleCandidates(profile, len(ids), len(channels[0]), maxEncodedBytes, sampleRate, policy == block.BlockCodecBest || policy == block.BlockCodecFLAC)
	return chooseBundle(policy, preferred, len(ids), maxEncodedBytes, bestPolicy, estimates,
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

func chooseBundle(policy block.BlockCodec, preferred wire.Algo, channelCount, maxEncodedBytes int, bestPolicy BestPolicy, estimates []payloadEstimate, encode func(wire.Algo) ([]byte, error)) (BundleEncoding, error) {
	if channelCount < 2 || maxEncodedBytes <= channelCount*flac.BundleChannelDescSize {
		return BundleEncoding{}, nil
	}
	if policy != block.BlockCodecBest && policy != block.BlockCodecFLAC {
		return BundleEncoding{}, nil
	}
	if policy == block.BlockCodecFLAC {
		filtered := estimates[:0]
		for _, estimate := range estimates {
			if estimate.algo == wire.AlgoNone || estimate.algo == wire.AlgoMultiChannelFLAC {
				filtered = append(filtered, estimate)
			}
		}
		estimates = filtered
	}
	ranked := rankPayloadEstimates(estimates, bestPolicy, preferred)
	if len(ranked) == 0 || ranked[0].algo == wire.AlgoNone {
		return BundleEncoding{}, nil
	}
	payload, err := encode(ranked[0].algo)
	if err != nil || len(payload) == 0 {
		return BundleEncoding{}, nil
	}
	encodedBytes := len(payload) + channelCount*flac.BundleChannelDescSize
	if encodedBytes >= maxEncodedBytes || (bestPolicy == BestPolicyBalanced && !worthwhileUpgrade(maxEncodedBytes, encodedBytes, candidateCost(wire.AlgoNone), candidateCost(ranked[0].algo))) {
		return BundleEncoding{}, nil
	}
	return BundleEncoding{Payload: payload, Algo: ranked[0].algo, Used: true}, nil
}
