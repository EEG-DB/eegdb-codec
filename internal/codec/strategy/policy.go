package strategy

import "github.com/EEG-DB/eegdb-codec/internal/codec/block"

import "github.com/EEG-DB/eegdb-codec/pkg/wire"

type SelectionMode uint8

const (
	SelectionFast SelectionMode = iota
	SelectionBalanced
	SelectionSmallest
)

func selectionMode(codec block.BlockCodec) SelectionMode {
	switch codec {
	case block.BlockCodecFast:
		return SelectionFast
	case block.BlockCodecSmallest:
		return SelectionSmallest
	default:
		return SelectionBalanced
	}
}

func adaptiveBlockCodec(mode SelectionMode) block.BlockCodec {
	switch mode {
	case SelectionFast:
		return block.BlockCodecFast
	case SelectionSmallest:
		return block.BlockCodecSmallest
	default:
		return block.BlockCodecBalanced
	}
}

const (
	balancedStartupBytesPerCost  = 32
	balancedBytesPermillePerCost = 10
)

func candidateCost(algo wire.Algo) int {
	switch algo {
	case wire.AlgoNone:
		return 0
	case wire.AlgoDeltaBitPack, wire.AlgoColumnar:
		return 1
	case wire.AlgoLZ4:
		return 2
	case wire.AlgoPredictiveRice, wire.AlgoFrameBitPack, wire.AlgoMultiChannelRice:
		return 3
	case wire.AlgoAdaptivePCM, wire.AlgoGraphRice:
		return 4
	case wire.AlgoLPCRice:
		return 5
	case wire.AlgoZstd:
		return 5
	case wire.AlgoFLAC, wire.AlgoMultiChannelFLAC:
		return 6
	case wire.AlgoWavPack:
		return 7
	default:
		return 8
	}
}

func worthwhileUpgrade(currentBytes, candidateBytes, currentCost, candidateCost int) bool {
	if candidateBytes >= currentBytes {
		return false
	}
	costIncrease := candidateCost - currentCost
	if costIncrease <= 0 {
		return true
	}
	savings := int64(currentBytes - candidateBytes)
	required := int64(costIncrease*balancedStartupBytesPerCost) +
		int64(currentBytes)*int64(costIncrease*balancedBytesPermillePerCost)/1000
	return savings >= required
}
