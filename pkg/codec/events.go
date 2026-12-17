package codec

import (
	"fmt"

	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/internal/codec/registry"
	sigevents "github.com/EEG-DB/eegdb-codec/internal/codec/signal/events"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// EncodeEvents 将事件列表编码为字典/RLE 形态，默认使用 Balanced 块压缩。
func EncodeEvents(events []wire.Event) (payload []byte, algo wire.Algo, err error) {
	return EncodeEventsWithCodec(events, BlockCodecBalanced)
}

// EncodeEventsWithCodec：信号层 dict → 可选 LZ4/Zstd；也可能退回未压缩。
func EncodeEventsWithCodec(events []wire.Event, blockCodec BlockCodec) (payload []byte, algo wire.Algo, err error) {
	if len(events) == 0 {
		return nil, 0, fmt.Errorf("empty events")
	}
	inner, err := sigevents.EncodeDict(events)
	if err != nil {
		return nil, 0, err
	}
	p, a, err := block.Wrap(inner, wire.AlgoRLE, internalBlockCodec(blockCodec))
	if err == nil && IsAdaptiveBlockCodec(blockCodec) {
		raw, rawErr := sigevents.EncodeRaw(events)
		if rawErr != nil {
			return nil, 0, rawErr
		}
		if len(raw) < len(p) {
			return raw, wire.AlgoNone, nil
		}
	}
	return p, a, err
}

// DecodeEvents 按 algo 解压事件列表；numEvents 为期望条数。
func DecodeEvents(payload []byte, algo wire.Algo, numEvents int) ([]wire.Event, error) {
	return registry.DecodeEvents(algo, payload, numEvents)
}

func EventsRawSize(events []wire.Event) (int, error) {
	return sigevents.RawSize(events)
}
