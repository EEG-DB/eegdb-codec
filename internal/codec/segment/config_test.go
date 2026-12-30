package segment_test

import (
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/stretchr/testify/assert"
)

func TestFrameSamples(t *testing.T) {
	assert.Equal(t, 250, segment.FrameSamples(0))
	assert.Equal(t, 512, segment.FrameSamples(512))
	assert.Equal(t, 256, segment.FrameSamples(255.5))
}
