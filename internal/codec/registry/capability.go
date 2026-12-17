package registry

import "github.com/EEG-DB/eegdb-codec/pkg/wire"

type capabilityKey struct {
	dataType wire.DataType
	algo     wire.Algo
}

var capabilities map[capabilityKey]struct{}

func registerCapability(dataType wire.DataType, algorithms ...wire.Algo) {
	for _, algorithm := range algorithms {
		capabilities[capabilityKey{dataType: dataType, algo: algorithm}] = struct{}{}
	}
}

// Supports reports whether the public codec can decode this data-type and
// algorithm pair. Bundle algorithms are storage-level routes and are excluded.
func Supports(dataType wire.DataType, algorithm wire.Algo) bool {
	_, ok := capabilities[capabilityKey{dataType: dataType, algo: algorithm}]
	return ok
}
