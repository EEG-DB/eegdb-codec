package segment_test

import (
	"testing"

	"github.com/eegdb/eegdb-codec/internal/codec/segment"
	"github.com/stretchr/testify/assert"
)

func TestSamplesForRate(t *testing.T) {
	segment.SetDurationSec(1.0)
	assert.Equal(t, 250, segment.SamplesForRate(250))
	assert.Equal(t, 512, segment.SamplesForRate(512))
	assert.Equal(t, 250, segment.SamplesForRate(0))

	segment.SetDurationSec(0.5)
	assert.Equal(t, 125, segment.SamplesForRate(250))
	segment.SetDurationSec(1.0)
}
