package segment

import (
	"math"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// FallbackSamples is used when the sample rate is unknown.
const FallbackSamples = 250
const DefaultDurationSec = wire.DefaultSegmentDurationSec

// SamplesForRate calculates an instance-scoped segment size.
func SamplesForRate(sampleRate, durationSec float64) int {
	if sampleRate <= 0 {
		return FallbackSamples
	}
	if durationSec <= 0 {
		durationSec = wire.DefaultSegmentDurationSec
	}
	n := int(math.Round(sampleRate * durationSec))
	if n < 1 {
		return 1
	}
	return n
}
