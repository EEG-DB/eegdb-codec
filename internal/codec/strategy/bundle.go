package strategy

import (
	"fmt"
	"sort"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/flac"
	"github.com/EEG-DB/eegdb-codec/internal/codec/multichannel"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

type encodedBundlePlan struct {
	payload []byte
	algo    wire.Algo
	bytes   int
}

// BundleEncoding is the winning multi-channel candidate. Used is false when
// separate per-channel payloads are no larger than every eligible bundle.
type BundleEncoding struct {
	Payload []byte
	Algo    wire.Algo
	Used    bool
}

// EncodeAdaptiveBundleInt16 applies the same adaptive mode used by scalar encoders
// to an aligned int16 channel group. maxEncodedBytes includes the bundle
// payload and one BundleChannelDesc per channel, but excludes storage headers.
func EncodeAdaptiveBundleInt16(channels [][]int16, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int) (BundleEncoding, error) {
	return encodeAdaptiveBundleInt16WithPolicy(channels, ids, sampleRate, policy, preferred, reuse, maxEncodedBytes, selectionMode(policy))
}

func graphSearchForMode(mode SelectionMode) multichannel.GraphSearch {
	if mode == SelectionSmallest {
		return multichannel.ArchiveGraph
	}
	if mode == SelectionBalanced {
		return multichannel.RangeGraph
	}
	return multichannel.StandardGraph
}

func encodeAdaptiveBundleInt16WithPolicy(channels [][]int16, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int, mode SelectionMode) (BundleEncoding, error) {
	profile := profileBundleWithSearch(channels, graphSearchForMode(mode))
	return encodeAdaptiveBundleInt16WithProfile(channels, ids, sampleRate, policy, preferred, maxEncodedBytes, mode, profile)
}

func encodeAdaptiveBundleInt16WithProfile(channels [][]int16, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, maxEncodedBytes int, mode SelectionMode, profile SignalProfile) (BundleEncoding, error) {
	if len(channels) == 0 {
		return BundleEncoding{}, nil
	}
	// FLAC writes independent subframes for these channel layouts and
	// decodes the entire group for a range read. Keep it explicit. Adaptive
	// groups use predictors that exploit the measured channel correlation.
	estimates := estimateBundleCandidatesWithSearch(profile, len(ids), len(channels[0]), maxEncodedBytes, sampleRate, policy == block.BlockCodecFLAC, graphSearchForMode(mode))
	estimates = filterEstimatesForMode(estimates, mode)
	return chooseBundle(policy, preferred, len(ids), maxEncodedBytes, mode, estimates,
		func(algo wire.Algo) ([]byte, error) {
			return encodeBundleInt16(channels, ids, sampleRate, algo, graphSearchForMode(mode))
		})
}

// EncodeAdaptiveBundleInt24 is the int24-host equivalent of EncodeAdaptiveBundleInt16.
func EncodeAdaptiveBundleInt24(channels [][]int32, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int) (BundleEncoding, error) {
	return encodeAdaptiveBundleInt24WithPolicy(channels, ids, sampleRate, policy, preferred, reuse, maxEncodedBytes, selectionMode(policy))
}

func encodeAdaptiveBundleInt24WithPolicy(channels [][]int32, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, reuse bool, maxEncodedBytes int, mode SelectionMode) (BundleEncoding, error) {
	profile := profileBundleWithSearch(channels, graphSearchForMode(mode))
	return encodeAdaptiveBundleInt24WithProfile(channels, ids, sampleRate, policy, preferred, maxEncodedBytes, mode, profile)
}

func encodeAdaptiveBundleInt24WithProfile(channels [][]int32, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred wire.Algo, maxEncodedBytes int, mode SelectionMode, profile SignalProfile) (BundleEncoding, error) {
	if len(channels) == 0 {
		return BundleEncoding{}, nil
	}
	estimates := estimateBundleCandidatesWithSearch(profile, len(ids), len(channels[0]), maxEncodedBytes, sampleRate, policy == block.BlockCodecFLAC, graphSearchForMode(mode))
	estimates = filterEstimatesForMode(estimates, mode)
	return chooseBundle(policy, preferred, len(ids), maxEncodedBytes, mode, estimates,
		func(algo wire.Algo) ([]byte, error) {
			return encodeBundleInt24(channels, ids, sampleRate, algo, graphSearchForMode(mode))
		})
}

func encodeBundleInt16(channels [][]int16, ids []uint16, sampleRate float64, algo wire.Algo, search multichannel.GraphSearch) ([]byte, error) {
	switch algo {
	case wire.AlgoMultiChannelFLAC:
		return flac.EncodeMCFBInt16(channels, ids, sampleRate)
	case wire.AlgoMultiChannelRice:
		return multichannel.EncodeMCRiceInt16(channels, ids, sampleRate)
	case wire.AlgoGraphRice:
		return multichannel.EncodeGraphRiceInt16WithSearch(channels, ids, sampleRate, search)
	default:
		return nil, nil
	}
}

func encodeBundleInt24(channels [][]int32, ids []uint16, sampleRate float64, algo wire.Algo, search multichannel.GraphSearch) ([]byte, error) {
	switch algo {
	case wire.AlgoMultiChannelFLAC:
		return flac.EncodeMCFBInt24(channels, ids, sampleRate)
	case wire.AlgoMultiChannelRice:
		return multichannel.EncodeMCRiceInt24(channels, ids, sampleRate)
	case wire.AlgoGraphRice:
		return multichannel.EncodeGraphRiceInt24WithSearch(channels, ids, sampleRate, search)
	default:
		return nil, nil
	}
}

func chooseBundle(policy block.BlockCodec, preferred wire.Algo, channelCount, maxEncodedBytes int, mode SelectionMode, estimates []payloadEstimate, encode func(wire.Algo) ([]byte, error)) (BundleEncoding, error) {
	if channelCount < 2 || maxEncodedBytes <= channelCount*flac.BundleChannelDescSize {
		return BundleEncoding{}, nil
	}
	if !block.IsAdaptive(policy) && policy != block.BlockCodecFLAC {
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
	// Graph search also creates parent dependencies during range reads.
	// Budget for both passes, allowing one percentage point of estimate
	// uncertainty near the trial boundary. Keep the startup charge intact.
	if mode == SelectionBalanced {
		filtered := estimates[:0]
		for _, estimate := range estimates {
			trialBytes := max(0, estimate.bytes-maxEncodedBytes/100)
			if estimate.algo == wire.AlgoGraphRice && !worthwhileUpgrade(maxEncodedBytes, trialBytes, 0, 2*candidateCost(estimate.algo)) {
				continue
			}
			filtered = append(filtered, estimate)
		}
		estimates = filtered
	}
	ranked := rankPayloadEstimates(estimates, mode, preferred)
	var firstErr error
	bundleSucceeded := false
	encoded := make([]encodedBundlePlan, 0, 2)
	primaryRank := -1
	for index, estimate := range ranked {
		plan := encodedBundlePlan{algo: estimate.algo, bytes: maxEncodedBytes}
		if estimate.algo != wire.AlgoNone {
			payload, err := encode(estimate.algo)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if len(payload) == 0 {
				if firstErr == nil {
					firstErr = fmt.Errorf("bundle encoder %s returned an empty payload", estimate.algo)
				}
				continue
			}
			plan.payload = payload
			plan.bytes = len(payload) + channelCount*flac.BundleChannelDescSize
			bundleSucceeded = true
		}
		encoded = append(encoded, plan)
		if primaryRank < 0 {
			primaryRank = index
			if !shouldValidatePCMChallenger(ranked, index, plan.bytes, maxEncodedBytes) {
				break
			}
			continue
		}
		break
	}
	if len(encoded) == 0 {
		if firstErr != nil {
			return BundleEncoding{}, firstErr
		}
		return BundleEncoding{}, nil
	}
	winner := chooseEncodedBundlePlan(encoded, mode)
	if winner.algo == wire.AlgoNone && firstErr != nil && !bundleSucceeded {
		return BundleEncoding{}, firstErr
	}
	if winner.algo == wire.AlgoNone || winner.bytes >= maxEncodedBytes ||
		(mode == SelectionBalanced && !worthwhileUpgrade(maxEncodedBytes, winner.bytes, candidateCost(wire.AlgoNone), candidateCost(winner.algo))) {
		return BundleEncoding{}, nil
	}
	return BundleEncoding{Payload: winner.payload, Algo: winner.algo, Used: true}, nil
}

func chooseEncodedBundlePlan(plans []encodedBundlePlan, policy SelectionMode) encodedBundlePlan {
	ordered := append([]encodedBundlePlan(nil), plans...)
	if policy == SelectionBalanced {
		sort.SliceStable(ordered, func(i, j int) bool {
			left, right := candidateCost(ordered[i].algo), candidateCost(ordered[j].algo)
			if left == right {
				return ordered[i].bytes < ordered[j].bytes
			}
			return left < right
		})
		winner := ordered[0]
		for _, candidate := range ordered[1:] {
			if worthwhileUpgrade(winner.bytes, candidate.bytes, candidateCost(winner.algo), candidateCost(candidate.algo)) {
				winner = candidate
			}
		}
		return winner
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].bytes < ordered[j].bytes })
	return ordered[0]
}
