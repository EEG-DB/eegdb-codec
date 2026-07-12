package compress

import (
	"fmt"

	"github.com/eegdb/eegdb-codec/internal/codec/block"
	sigevents "github.com/eegdb/eegdb-codec/internal/codec/signal/events"
	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

func EncodeEvents(events []wire.Event) (payload []byte, algo uint8, err error) {
	return EncodeEventsWithCodec(events, codec.BlockCodecBest)
}

func EncodeEventsWithCodec(events []wire.Event, blockCodec codec.BlockCodec) (payload []byte, algo uint8, err error) {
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
	switch wire.Algo(algo) {
	case wire.AlgoRLE:
		return sigevents.DecodeDict(payload, numEvents)
	case wire.AlgoLZ4, wire.AlgoZstd:
		inner, err := block.Unwrap(payload, wire.Algo(algo), block.MaxInnerSize)
		if err != nil {
			return nil, err
		}
		return sigevents.DecodeDict(inner, numEvents)
	case wire.AlgoNone:
		return sigevents.DecodeRaw(payload, numEvents)
	default:
		return nil, fmt.Errorf("unsupported event compression algo: %d", algo)
	}
}
