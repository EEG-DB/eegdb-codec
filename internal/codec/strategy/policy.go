package strategy

import "github.com/eegdb/eegdb-codec/pkg/wire"

type BestPolicy uint8

const (
	BestPolicySmallest BestPolicy = iota
	BestPolicyBalanced
)

const (
	balancedMinSavingsBytes    = 256
	balancedMinSavingsPermille = 50
)

func candidateCost(algo wire.Algo) int {
	switch algo {
	case wire.AlgoNone:
		return 0
	case wire.AlgoDeltaBitPack:
		return 1
	case wire.AlgoLZ4:
		return 2
	case wire.AlgoPredictiveRice, wire.AlgoFrameBitPack, wire.AlgoMultiChannelRice:
		return 3
	case wire.AlgoAdaptivePCM, wire.AlgoGraphRice:
		return 4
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

func worthwhileUpgrade(currentBytes, candidateBytes int) bool {
	if candidateBytes >= currentBytes {
		return false
	}
	savings := currentBytes - candidateBytes
	return savings >= balancedMinSavingsBytes && savings*1000 >= currentBytes*balancedMinSavingsPermille
}
