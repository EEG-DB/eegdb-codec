package segment

import (
	"math"

	"github.com/eegdb/eegdb-codec/pkg/wire"
)

const FallbackSamples = 250

var durationSec = wire.DefaultSegmentDurationSec

func SetDurationSec(sec float64) {
	if sec > 0 {
		durationSec = sec
	}
}

func DurationSec() float64 {
	return durationSec
}

func SamplesForRate(sampleRate float64) int {
	if sampleRate <= 0 {
		return FallbackSamples
	}
	n := int(math.Round(sampleRate * durationSec))
	if n < 1 {
		return 1
	}
	return n
}
