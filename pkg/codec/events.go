package codec

import (
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	"github.com/eegdb/eegdb-codec/internal/codec/registry"
	sigevents "github.com/eegdb/eegdb-codec/internal/codec/signal/events"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

func EncodeEvents(events []wire.Event) (payload []byte, algo uint8, err error) {
	return EncodeEventsWithCodec(events, BlockCodecBest)
}

func EncodeEventsWithCodec(events []wire.Event, blockCodec BlockCodec) (payload []byte, algo uint8, err error) {
	if len(events) == 0 {
		return nil, 0, fmt.Errorf("empty events")
	}
	inner, err := sigevents.EncodeDict(events)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoRLE, blockCodec)
	return p, uint8(a), err
}

func DecodeEvents(payload []byte, algo uint8, numEvents int) ([]wire.Event, error) {
	return registry.DecodeEvents(wire.Algo(algo), payload, numEvents)
}
