package events

import (
	"encoding/binary"
	"fmt"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// EncodeDict compresses events with string dictionary encoding.
func EncodeDict(events []wire.Event) ([]byte, error) {
	type dictKey struct {
		code string
		desc string
	}
	dictIndex := make(map[dictKey]uint16)
	dict := make([]dictKey, 0)

	for _, e := range events {
		key := dictKey{code: e.Code, desc: e.Description}
		if _, ok := dictIndex[key]; !ok {
			if len(dict) >= int(^uint16(0)) {
				return nil, fmt.Errorf("event dictionary overflow")
			}
			dictIndex[key] = uint16(len(dict))
			dict = append(dict, key)
		}
	}

	size := 4 + 2
	for _, d := range dict {
		if len(d.code) > int(^uint16(0)) || len(d.desc) > int(^uint16(0)) {
			return nil, fmt.Errorf("event string too long")
		}
		size += 4 + len(d.code) + len(d.desc)
	}
	size += len(events) * (8 + 8 + 2 + 2)

	out := make([]byte, 0, size)
	buf := make([]byte, 8)
	binary.LittleEndian.PutUint32(buf, uint32(len(events)))
	out = append(out, buf[:4]...)
	binary.LittleEndian.PutUint16(buf, uint16(len(dict)))
	out = append(out, buf[:2]...)

	for _, d := range dict {
		binary.LittleEndian.PutUint16(buf, uint16(len(d.code)))
		out = append(out, buf[:2]...)
		out = append(out, d.code...)
		binary.LittleEndian.PutUint16(buf, uint16(len(d.desc)))
		out = append(out, buf[:2]...)
		out = append(out, d.desc...)
	}

	for _, e := range events {
		key := dictKey{code: e.Code, desc: e.Description}
		idx := dictIndex[key]
		binary.LittleEndian.PutUint64(buf, uint64(e.Onset))
		out = append(out, buf...)
		binary.LittleEndian.PutUint64(buf, uint64(e.Duration))
		out = append(out, buf...)
		binary.LittleEndian.PutUint16(buf, e.ChannelID)
		out = append(out, buf[:2]...)
		binary.LittleEndian.PutUint16(buf, idx)
		out = append(out, buf[:2]...)
	}
	return out, nil
}

// EncodeRaw is the size baseline for Best. It mirrors DecodeRaw exactly.
func EncodeRaw(events []wire.Event) ([]byte, error) {
	size, err := RawSize(events)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, size)
	buf := make([]byte, 8)
	for _, event := range events {
		binary.LittleEndian.PutUint64(buf, uint64(event.Onset))
		out = append(out, buf...)
		binary.LittleEndian.PutUint64(buf, uint64(event.Duration))
		out = append(out, buf...)
		binary.LittleEndian.PutUint16(buf, event.ChannelID)
		out = append(out, buf[:2]...)
		binary.LittleEndian.PutUint16(buf, uint16(len(event.Code)))
		out = append(out, buf[:2]...)
		out = append(out, event.Code...)
		binary.LittleEndian.PutUint16(buf, uint16(len(event.Description)))
		out = append(out, buf[:2]...)
		out = append(out, event.Description...)
	}
	return out, nil
}

func RawSize(events []wire.Event) (int, error) {
	size := 0
	for _, event := range events {
		if len(event.Code) > int(^uint16(0)) || len(event.Description) > int(^uint16(0)) {
			return 0, fmt.Errorf("event string too long")
		}
		recordSize := 22 + len(event.Code) + len(event.Description)
		if recordSize > int(^uint(0)>>1)-size {
			return 0, fmt.Errorf("event raw size overflow")
		}
		size += recordSize
	}
	return size, nil
}

// DecodeDict decompresses dictionary-encoded events.
func DecodeDict(data []byte, n int) ([]wire.Event, error) {
	if n < 0 || len(data) < 6 {
		return nil, fmt.Errorf("event dict payload too short")
	}
	numEvents := int(binary.LittleEndian.Uint32(data[0:4]))
	if numEvents != n {
		return nil, fmt.Errorf("event count mismatch: header %d chunk %d", numEvents, n)
	}
	dictCount := int(binary.LittleEndian.Uint16(data[4:6]))
	off := 6

	// Every dictionary entry needs two string lengths. Reserve the fixed
	// record bytes before allocating either table.
	if n > (len(data)-off)/20 || dictCount > (len(data)-off-n*20)/4 {
		return nil, fmt.Errorf("event count or dictionary size exceeds payload")
	}
	dict := make([]struct{ code, desc string }, dictCount)
	for i := 0; i < dictCount; i++ {
		if off+2 > len(data) {
			return nil, fmt.Errorf("truncated event dict code len %d", i)
		}
		codeLen := int(binary.LittleEndian.Uint16(data[off : off+2]))
		off += 2
		if off+codeLen > len(data) {
			return nil, fmt.Errorf("truncated event dict code %d", i)
		}
		code := string(data[off : off+codeLen])
		off += codeLen
		if off+2 > len(data) {
			return nil, fmt.Errorf("truncated event dict desc len %d", i)
		}
		descLen := int(binary.LittleEndian.Uint16(data[off : off+2]))
		off += 2
		if off+descLen > len(data) {
			return nil, fmt.Errorf("truncated event dict desc %d", i)
		}
		desc := string(data[off : off+descLen])
		off += descLen
		dict[i] = struct{ code, desc string }{code: code, desc: desc}
	}

	if len(data)-off != n*20 {
		return nil, fmt.Errorf("event record length mismatch")
	}
	events := make([]wire.Event, 0, n)
	for i := 0; i < n; i++ {
		e := wire.Event{
			Onset:     int64(binary.LittleEndian.Uint64(data[off : off+8])),
			Duration:  int64(binary.LittleEndian.Uint64(data[off+8 : off+16])),
			ChannelID: binary.LittleEndian.Uint16(data[off+16 : off+18]),
		}
		idx := int(binary.LittleEndian.Uint16(data[off+18 : off+20]))
		off += 20
		if idx < 0 || idx >= len(dict) {
			return nil, fmt.Errorf("invalid event dict index %d at event %d", idx, i)
		}
		e.Code = dict[idx].code
		e.Description = dict[idx].desc
		events = append(events, e)
	}
	if off != len(data) {
		return nil, fmt.Errorf("trailing event dict bytes: %d", len(data)-off)
	}
	return events, nil
}

// DecodeRaw decodes uncompressed event chunks emitted by EncodeRaw.
func DecodeRaw(data []byte, n int) ([]wire.Event, error) {
	if n < 0 || n > len(data)/22 {
		return nil, fmt.Errorf("invalid raw event count %d for %d bytes", n, len(data))
	}
	events := make([]wire.Event, 0, n)
	off := 0
	for i := 0; i < n; i++ {
		if off+20 > len(data) {
			return nil, fmt.Errorf("truncated event %d header", i)
		}
		e := wire.Event{
			Onset:     int64(binary.LittleEndian.Uint64(data[off : off+8])),
			Duration:  int64(binary.LittleEndian.Uint64(data[off+8 : off+16])),
			ChannelID: binary.LittleEndian.Uint16(data[off+16 : off+18]),
		}
		codeLen := int(binary.LittleEndian.Uint16(data[off+18 : off+20]))
		off += 20
		if off+codeLen > len(data) {
			return nil, fmt.Errorf("truncated event %d code", i)
		}
		e.Code = string(data[off : off+codeLen])
		off += codeLen
		if off+2 > len(data) {
			return nil, fmt.Errorf("truncated event %d desc len", i)
		}
		descLen := int(binary.LittleEndian.Uint16(data[off : off+2]))
		off += 2
		if off+descLen > len(data) {
			return nil, fmt.Errorf("truncated event %d desc", i)
		}
		e.Description = string(data[off : off+descLen])
		off += descLen
		events = append(events, e)
	}
	if off != len(data) {
		return nil, fmt.Errorf("trailing event bytes: %d", len(data)-off)
	}
	return events, nil
}
