package strategy

import (
	"errors"
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/wire"
)

func TestRunBestCandidatesUsesSuccessfulFallback(t *testing.T) {
	payload, algo, err := runBestCandidates([]func() ([]byte, wire.Algo, error){
		func() ([]byte, wire.Algo, error) { return nil, 0, errors.New("baseline failed") },
		func() ([]byte, wire.Algo, error) { return []byte{1, 2}, wire.AlgoPredictiveRice, nil },
	})
	if err != nil {
		t.Fatalf("run candidates: %v", err)
	}
	if algo != wire.AlgoPredictiveRice || len(payload) != 2 {
		t.Fatalf("result = %s/%v", algo, payload)
	}
}
