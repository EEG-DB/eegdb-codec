package strategy

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eegdb/eegdb-codec/pkg/wire"
)

func TestRunBestCandidatesUsesSuccessfulFallback(t *testing.T) {
	result, err := runBestCandidates([]func() ([]byte, wire.Algo, error){
		func() ([]byte, wire.Algo, error) { return nil, 0, errors.New("baseline failed") },
		func() ([]byte, wire.Algo, error) { return []byte{1, 2}, wire.AlgoPredictiveRice, nil },
	}, BestPolicySmallest, 2)
	if err != nil {
		t.Fatalf("run candidates: %v", err)
	}
	if result.algo != wire.AlgoPredictiveRice || len(result.payload) != 2 {
		t.Fatalf("result = %s/%v", result.algo, result.payload)
	}
}

func TestBalancedPolicyRequiresMaterialSavings(t *testing.T) {
	candidates := []pcmCandidate{
		{payload: make([]byte, 10000), algo: wire.AlgoNone},
		{payload: make([]byte, 8000), algo: wire.AlgoLZ4},
		{payload: make([]byte, 7700), algo: wire.AlgoZstd},
	}
	balanced, _, err := pickBestCandidates(candidates, BestPolicyBalanced)
	if err != nil {
		t.Fatal(err)
	}
	if balanced.algo != wire.AlgoLZ4 {
		t.Fatalf("balanced chose %s", balanced.algo)
	}
	smallest, _, err := pickBestCandidates(candidates, BestPolicySmallest)
	if err != nil {
		t.Fatal(err)
	}
	if smallest.algo != wire.AlgoZstd {
		t.Fatalf("smallest chose %s", smallest.algo)
	}
}

func TestCandidateWorkersRespectLocalConcurrency(t *testing.T) {
	var active, peak atomic.Int32
	jobs := make([]func() ([]byte, wire.Algo, error), 8)
	for i := range jobs {
		jobs[i] = func() ([]byte, wire.Algo, error) {
			current := active.Add(1)
			for {
				old := peak.Load()
				if current <= old || peak.CompareAndSwap(old, current) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			active.Add(-1)
			return []byte{1}, wire.AlgoNone, nil
		}
	}
	if _, err := runBestCandidates(jobs, BestPolicySmallest, 2); err != nil {
		t.Fatal(err)
	}
	if peak.Load() > 2 {
		t.Fatalf("peak concurrency = %d", peak.Load())
	}
}
