package strategy

import (
	"math"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/multichannel"
	"github.com/stretchr/testify/require"
)

func TestSignalProfileCapturesTypicalAndWorstCaseWidths(t *testing.T) {
	values := make([]int16, 4096)
	for i := range values {
		values[i] = int16(i / 8)
	}
	values[len(values)-1] += 1000

	profile := profileValues(values, 512)
	require.Greater(t, profile.deltaBits, profile.deltaP90Bits)
	require.Greater(t, profile.secondBits, profile.secondP90Bits)
	require.Greater(t, profile.zeroPermille, uint16(500))
}

func TestSignalProfileSamplingCostIsBounded(t *testing.T) {
	values := make([]int32, 1_000_000)
	for i := range values {
		values[i] = int32(i)
	}

	profile := profileValues(values, 512)
	require.Equal(t, uint8(1), profile.deltaP90Bits)
	require.LessOrEqual(t, profile.secondP90Bits, uint8(1))
}

func TestModeProfileBudgetsReduceFeatureReads(t *testing.T) {
	valueAt := func(reads *int) func(int) int64 {
		return func(index int) int64 {
			*reads++
			return int64(index)
		}
	}
	var fastReads, fullReads int
	profileIndexedValuesWithBudget(1_000_000, 512, fastProfileTransitions, 2, valueAt(&fastReads))
	profileIndexedValuesWithBudget(1_000_000, 512, maxProfileTransitions, 4, valueAt(&fullReads))
	require.LessOrEqual(t, fastReads, 400)
	require.Greater(t, fullReads, fastReads*4)
}

func TestSignalProfileSamplesAdjacentTransitionsWithoutAliasing(t *testing.T) {
	values := make([]int16, 4096)
	for i := range values {
		values[i] = int16((i*7919)%65535 - 32768)
	}

	profile := profileValues(values, 512)
	require.GreaterOrEqual(t, profile.deltaP90Bits, uint8(13))
	require.GreaterOrEqual(t, profile.segmentDeltaMeanBits, uint8(14))
}

func TestSignalProfileDoesNotCreateSecondDifferencesAcrossWindows(t *testing.T) {
	values := make([]int32, 100_000)
	for i := range values {
		values[i] = int32(i * 7)
	}

	profile := profileValues(values, 1000)
	require.Equal(t, uint8(0), profile.secondBits)
	require.Equal(t, uint8(0), profile.secondP90Bits)
}

func TestSignalProfileExcludesDeltaAcrossSegmentBoundaries(t *testing.T) {
	values := make([]int16, 1024)
	for i := range values {
		values[i] = int16(i % 512)
	}

	profile := profileValues(values, 512)
	require.Equal(t, uint8(2), profile.segmentDeltaMeanBits)
	require.Equal(t, uint8(2), profile.segmentDeltaP90Bits)
	require.Greater(t, profile.deltaBits, profile.segmentDeltaP90Bits)
}

func TestSignalProfileDetectsDistributionDrift(t *testing.T) {
	stable := make([]int16, 4096)
	noisy := make([]int16, 4096)
	for i := range stable {
		stable[i] = int16(i / 16)
		noisy[i] = int16((i*7919)%65535 - 32768)
	}

	require.True(t, profileDrifted(profileValues(stable, 512), profileValues(noisy, 512)))
}

func TestBundleProfileReuseMatchesFullProfile(t *testing.T) {
	channels := make([][]int16, 4)
	profiles := make([]SignalProfile, len(channels))
	for channel := range channels {
		channels[channel] = make([]int16, 4096)
		for index := range channels[channel] {
			channels[channel][index] = int16(index/8 + channel*3)
		}
		profiles[channel] = profileValues(channels[channel], len(channels[channel]))
	}
	require.Equal(t, profileBundle(channels), profileBundleFromProfiles(channels, profiles))
}

func TestGraphParentProbeKeepsMostCorrelatedChannel(t *testing.T) {
	channels := make([][]int16, 10)
	for channel := range channels {
		channels[channel] = make([]int16, 4096)
		for index := range channels[channel] {
			channels[channel][index] = int16((index*(channel+3)*17)%30000 - 15000)
		}
	}
	for index := range channels[9] {
		channels[9][index] = channels[3][index] + 7
	}
	selected := multichannel.GraphParents(channels, 9, multichannel.StandardGraph)
	require.Contains(t, selected, 3)
}

func TestBlendProfileIncludesEstimatorFeatures(t *testing.T) {
	a := SignalProfile{deltaP90Bits: 4, secondP90Bits: 8}
	b := SignalProfile{deltaP90Bits: 8, secondP90Bits: 12}

	blended := blendProfile(a, b)
	require.Equal(t, uint8(5), blended.deltaP90Bits)
	require.Equal(t, uint8(9), blended.secondP90Bits)
}

func TestBundleProfileAggregatesEveryChannel(t *testing.T) {
	smooth := make([]int16, 4096)
	noisy := make([]int16, 4096)
	for i := range smooth {
		smooth[i] = int16(i / 8)
		noisy[i] = int16((i*7919)%65535 - 32768)
	}

	firstOnly := profileValues(smooth, len(smooth))
	bundle := profileBundle([][]int16{smooth, noisy})
	require.Greater(t, bundle.bundleIndependentRiceBitsPermille, firstOnly.riceBitsPermille)
	require.NotZero(t, bundle.bundleReferenceRiceBitsPermille)
	require.NotZero(t, bundle.bundleGraphRiceBitsPermille)
}

func TestBundleProfilePricesReferenceResiduals(t *testing.T) {
	base := make([]int16, 4096)
	close := make([]int16, 4096)
	for i := range base {
		base[i] = int16(5000 * math.Sin(float64(i)*0.03))
		close[i] = base[i] + int16(i%5-2)
	}

	bundle := profileBundle([][]int16{base, close})
	require.Less(t, bundle.bundleReferenceRiceBitsPermille, bundle.bundleIndependentRiceBitsPermille)
}
