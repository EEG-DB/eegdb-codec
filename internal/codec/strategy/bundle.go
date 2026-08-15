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
	Algo    uint8
	Used    bool
}

// EncodeBestBundleInt16 applies the same Best policy used by scalar encoders
// to an aligned int16 channel group. maxEncodedBytes includes the bundle
// payload and one BundleChannelDesc per channel, but excludes storage headers.
func EncodeBestBundleInt16(channels [][]int16, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred uint8, reuse bool, maxEncodedBytes int) (BundleEncoding, error) {
	return chooseBundle(policy, wire.Algo(preferred), reuse, len(ids), maxEncodedBytes,
		func(algo wire.Algo) ([]byte, error) { return encodeBundleInt16(channels, ids, sampleRate, algo) })
}

// EncodeBestBundleInt24 is the int24-host equivalent of EncodeBestBundleInt16.
func EncodeBestBundleInt24(channels [][]int32, ids []uint16, sampleRate float64, policy block.BlockCodec, preferred uint8, reuse bool, maxEncodedBytes int) (BundleEncoding, error) {
	return chooseBundle(policy, wire.Algo(preferred), reuse, len(ids), maxEncodedBytes,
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

func chooseBundle(policy block.BlockCodec, preferred wire.Algo, reuse bool, channelCount, maxEncodedBytes int, encode func(wire.Algo) ([]byte, error)) (BundleEncoding, error) {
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

	best := BundleEncoding{}
	for _, algo := range algorithms {
		payload, err := encode(algo)
		if err != nil {
			if reuse {
				return chooseBundle(policy, wire.AlgoNone, false, channelCount, maxEncodedBytes, encode)
			}
			continue
		}
		encodedBytes := len(payload) + channelCount*flac.BundleChannelDescSize
		if len(payload) > 0 && encodedBytes < maxEncodedBytes && (!best.Used || len(payload) < len(best.Payload)) {
			best = BundleEncoding{Payload: payload, Algo: uint8(algo), Used: true}
		}
	}
	return best, nil
}
