package segment_test

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/stretchr/testify/assert"
)

func TestSamplesForRate(t *testing.T) {
	assert.Equal(t, 250, segment.SamplesForRate(250, 1))
	assert.Equal(t, 512, segment.SamplesForRate(512, 1))
	assert.Equal(t, 250, segment.SamplesForRate(0, 0.5))
	assert.Equal(t, 125, segment.SamplesForRate(250, 0.5))
	assert.Equal(t, 250, segment.SamplesForRate(250, 0))
}
