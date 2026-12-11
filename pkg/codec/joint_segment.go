package codec

import "github.com/eegdb/eegdb-codec/internal/codec/strategy"

// JointOptions sets the bounded search budget for experimental cross-encoder
// segmentation. The result is a plan of independently decodable payloads, not
// a single wire payload. Callers must provide their own segment directory.
type JointOptions = strategy.JointOptions
type JointSegment = strategy.JointSegment
type JointPlan = strategy.JointPlan

func PlanJointInt16(samples []int16, sampleRate, segmentDurationSec float64, options JointOptions) (JointPlan, error) {
	return strategy.PlanJointInt16(samples, sampleRate, segmentDurationSec, options)
}

func PlanJointInt24(samples []int32, sampleRate, segmentDurationSec float64, options JointOptions) (JointPlan, error) {
	return strategy.PlanJointInt24(samples, sampleRate, segmentDurationSec, options)
}
