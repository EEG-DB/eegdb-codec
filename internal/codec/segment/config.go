package segment

import "math"

// FallbackSamples is used when the sample rate is unknown.
const FallbackSamples = 250

// FrameSamples provides a nominal one-second frame for signal profiling and
// codecs with regular frames. Delta planning works directly on all samples.
func FrameSamples(sampleRate float64) int {
	if sampleRate <= 0 {
		return FallbackSamples
	}
	return max(1, int(math.Round(sampleRate)))
}
