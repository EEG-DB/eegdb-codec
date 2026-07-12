package codec

import "github.com/eegdb/eegdb-codec/internal/codec/segment"

// SetSegmentDurationSec sets the delta+bitpack segment window in seconds (import/flush path).
func SetSegmentDurationSec(sec float64) {
	segment.SetDurationSec(sec)
}
