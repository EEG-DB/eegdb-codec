package registry

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
)

func TestRegisteredDecodersPopulateCapabilities(t *testing.T) {
	for algorithm := range int16Decoders {
		require.True(t, Supports(wire.DataTypeADC_RAW_INT16, algorithm))
	}
	for algorithm := range int32Decoders {
		require.True(t, Supports(wire.DataTypeADC_RAW_INT24, algorithm))
	}
	for algorithm := range float32Decoders {
		require.True(t, Supports(wire.DataTypeFLOAT32, algorithm))
	}
	for algorithm := range float64Decoders {
		require.True(t, Supports(wire.DataTypeFLOAT64, algorithm))
	}
	for algorithm := range int64Decoders {
		require.True(t, Supports(wire.DataTypeINT64, algorithm))
	}
	for algorithm := range eventsDecoders {
		require.True(t, Supports(wire.DataTypeEVENT, algorithm))
	}
}

func TestCapabilitiesRejectCrossTypeAlgorithms(t *testing.T) {
	require.False(t, Supports(wire.DataTypeFLOAT32, wire.AlgoPredictiveRice))
	require.False(t, Supports(wire.DataTypeINT64, wire.AlgoGorillaXOR))
	require.False(t, Supports(wire.DataTypeADC_RAW_INT16, wire.AlgoFrameBitPack))
	require.False(t, Supports(wire.DataTypeADC_RAW_INT24, wire.AlgoUVQuantize))
}
