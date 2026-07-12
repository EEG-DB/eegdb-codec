package segment

import (
	"math"

	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// FallbackSamples：采样率未知时的默认段长（约对应 250Hz × 1s）。
const FallbackSamples = 250

var durationSec = wire.DefaultSegmentDurationSec

// SetDurationSec 覆盖全局分段时长（秒）；≤0 忽略。
func SetDurationSec(sec float64) {
	if sec > 0 {
		durationSec = sec
	}
}

// DurationSec 返回当前分段时长（秒）。
func DurationSec() float64 {
	return durationSec
}

// SamplesForRate 按采样率计算一段应包含的采样点数。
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
