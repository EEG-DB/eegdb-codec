package integration_test

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCABIDecodeMatchesGoAPI(t *testing.T) {
	samples := []int16{100, 101, 102, 103, 104, 105}
	payload, algo, err := codec.EncodeInt16Samples(samples)
	require.NoError(t, err)

	got, err := codec.DecodeInt16Samples(payload, algo, len(samples))
	require.NoError(t, err)
	assert.Equal(t, samples, got)

	raw, code, err := codec.DecodeRaw(wire.DataTypeADC_RAW_INT16, wire.Algo(algo), len(samples), payload)
	require.NoError(t, err)
	assert.Equal(t, codec.CABI_OK, code)
	assert.Equal(t, len(samples)*2, len(raw))
}

func TestCABIRejectsUnsupportedCombination(t *testing.T) {
	_, code, err := codec.DecodeRaw(wire.DataTypeEVENT, wire.AlgoRLE, 1, []byte{1})
	require.Error(t, err)
	assert.Equal(t, codec.CABIErrUnsupported, code)
}
