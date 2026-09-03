package strategy

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSignalProfileCapturesTypicalAndWorstCaseWidths(t *testing.T) {
	values := make([]int16, 4096)
	for i := range values {
		values[i] = int16(i / 8)
	}
	values[len(values)-1] += 1000

	profile := profileValues(values)
	require.Greater(t, profile.deltaBits, profile.deltaP90Bits)
	require.Greater(t, profile.secondBits, profile.secondP90Bits)
	require.Greater(t, profile.zeroPermille, uint16(500))
}

func TestSignalProfileSamplingCostIsBounded(t *testing.T) {
	values := make([]int32, 1_000_000)
	for i := range values {
		values[i] = int32(i)
	}

	profile := profileValues(values)
	require.LessOrEqual(t, profile.deltaP90Bits, uint8(10))
	require.LessOrEqual(t, profile.secondP90Bits, uint8(1))
}

func TestSignalProfileDetectsDistributionDrift(t *testing.T) {
	stable := make([]int16, 4096)
	noisy := make([]int16, 4096)
	for i := range stable {
		stable[i] = int16(i / 16)
		noisy[i] = int16((i*7919)%65535 - 32768)
	}

	require.True(t, profileDrifted(profileValues(stable), profileValues(noisy)))
}

func TestBlendProfileIncludesEstimatorFeatures(t *testing.T) {
	a := signalProfile{deltaP90Bits: 4, secondP90Bits: 8}
	b := signalProfile{deltaP90Bits: 8, secondP90Bits: 12}

	blended := blendProfile(a, b)
	require.Equal(t, uint8(5), blended.deltaP90Bits)
	require.Equal(t, uint8(9), blended.secondP90Bits)
}
