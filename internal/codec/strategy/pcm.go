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

// EncodeInt16 selects the smallest payload among enabled int16 PCM codecs.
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

// EncodeInt32 selects the smallest payload among enabled int32 PCM codecs.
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
