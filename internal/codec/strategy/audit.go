package strategy

import (
	"fmt"
	"time"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/lpcrice"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// CandidateMeasurement compares a planned family with its final wire payload.
// Delta may include a secondary wrapper. Attempt is zero for untried plans.
type CandidateMeasurement struct {
	Family, Wire       wire.Algo
	Estimated, Attempt int
	Payload            []byte
}

// EstimateAudit is a cold-start diagnostic for a single PCM window.
type EstimateAudit struct {
	// Keep scalar estimates separate from post-selection dictionary and archive trials.
	FinalWire             wire.Algo
	FinalPayload          []byte
	FinalPlan             wire.Algo
	FinalEstimate         int
	Candidates            []CandidateMeasurement
	Selected              wire.Algo
	Planning, Competition time.Duration
}

// AuditEstimates runs the production planner and selector, then independently
// encodes every admitted candidate. No calibration or cache crosses windows.
func AuditEstimates[T int16 | int32](x []T, rate float64, mode SelectionMode) (EstimateAudit, error) {
	var a EstimateAudit
	if len(x) == 0 {
		return a, fmt.Errorf("empty PCM window")
	}
	start := time.Now()
	size := segment.FrameSamples(rate)
	var plans []estimatedPCMPlan
	switch v := any(x).(type) {
	case []int16:
		plans = int16Plans(v, rate, profileValuesForMode(v, size, 2, mode), mode, estimateScales{})
	case []int32:
		plans = int32Plans(v, rate, profileValuesForMode(v, size, 3, mode), mode, estimateScales{})
	}
	a.Planning = time.Since(start)
	a.Candidates = make([]CandidateMeasurement, len(plans))
	// Instrument copies only. Keep the unmodified plans for the exhaustive pass.
	traced := append([]estimatedPCMPlan(nil), plans...)
	attempts := 0
	for i, p := range plans {
		mark := func() { attempts++; a.Candidates[i].Attempt = attempts }
		if p.prepareLPC != nil {
			traced[i].prepareLPC = func() (*lpcrice.Prepared, error) { mark(); return p.prepareLPC() }
		} else {
			traced[i].encode = func() ([]byte, wire.Algo, error) { mark(); return p.encode() }
		}
	}
	start = time.Now()
	winner, err := encodeEstimatedPCMPlans(traced, mode, wire.AlgoNone)
	a.Competition = time.Since(start)
	if err != nil {
		return a, err
	}
	a.Selected = winner.plannedAlgo
	final := winner
	if mode != SelectionFast {
		final = considerDiscrete(x, final)
	}
	a.FinalPlan, a.FinalEstimate = final.plannedAlgo, final.decisionEstimate
	switch values := any(x).(type) {
	case []int16:
		a.FinalPayload, a.FinalWire = archiveInt16(values, mode, final.payload, final.algo)
	case []int32:
		a.FinalPayload, a.FinalWire = refineResidual(values, mode, final.payload, final.algo)
	}
	for i, p := range plans {
		c := &a.Candidates[i]
		c.Family, c.Estimated = p.algo, p.bytes
		if p.prepareLPC != nil {
			prepared, e := p.prepareLPC()
			if e != nil {
				return a, e
			}
			c.Payload, c.Wire = prepared.Encode(), p.algo
		} else {
			c.Payload, c.Wire, err = p.encode()
			if err != nil {
				return a, fmt.Errorf("%s: %w", p.algo, err)
			}
		}
		if c.Family == a.Selected && len(c.Payload) != len(winner.payload) {
			return a, fmt.Errorf("inconsistent %s payload size", c.Family)
		}
	}
	return a, nil
}

// AuditBundleCosts bypasses cost pruning so the benchmark can measure
// rejected candidates too. Sizes include per-channel bundle descriptors.
func AuditBundleCosts[T int16 | int32](x [][]T, profiles []SignalProfile, rate float64) (reference, graph int) {
	if len(x) < 2 || len(x) != len(profiles) {
		return 0, 0
	}
	p := profileBundleFromProfiles(x, profiles)
	for _, e := range estimateBundleCandidates(p, len(x), len(x[0]), int(^uint(0)>>1), rate, false) {
		switch e.algo {
		case wire.AlgoMultiChannelRice:
			reference = e.bytes
		case wire.AlgoGraphRice:
			graph = e.bytes
		}
	}
	return
}
