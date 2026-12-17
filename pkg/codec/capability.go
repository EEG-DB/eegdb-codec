package codec

import (
	"github.com/EEG-DB/eegdb-codec/internal/codec/registry"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// Supports reports whether DecodeRaw supports a scalar data-type/algorithm
// pair. Event and multi-channel bundle decoding use dedicated APIs.
func Supports(dataType wire.DataType, algorithm wire.Algo) bool {
	return dataType != wire.DataTypeEVENT && registry.Supports(dataType, algorithm)
}
