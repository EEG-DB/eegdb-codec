package sharedhuffman

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"

	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

// TrainModel serializes a reusable difference model. Callers persist the
// returned bytes in a container-level dictionary and bind referenced payloads
// to modelID.
func TrainModel(samples []int32, bits, limit int) ([]byte, error) {
	if len(samples) < 1 || (bits != 16 && bits != 24) {
		return nil, fmt.Errorf("invalid shared Huffman training input")
	}
	if limit <= 0 || limit > len(samples) {
		limit = len(samples)
	}
	for _, value := range samples[:limit] {
		if int64(value) < -(int64(1)<<(bits-1)) || int64(value) >= int64(1)<<(bits-1) {
			return nil, fmt.Errorf("shared Huffman training input out of range")
		}
	}
	m, err := train(samples[:limit])
	if err != nil {
		return nil, err
	}
	data := m.marshal()
	if len(data) > maxModelBytes {
		return nil, fmt.Errorf("shared Huffman model too large")
	}
	return data, nil
}

func ValidateModel(data []byte, bits int) error {
	if (bits != 16 && bits != 24) || len(data) < 2 || len(data) > maxModelBytes {
		return fmt.Errorf("invalid shared Huffman model size")
	}
	_, err := parseModel(data, bits)
	return err
}

// ReusableModel is validated once when a container dictionary is opened.
type ReusableModel struct {
	inner *model
	bits  int
}

func ParseReusableModel(data []byte, bits int) (*ReusableModel, error) {
	if (bits != 16 && bits != 24) || len(data) < 2 || len(data) > maxModelBytes {
		return nil, fmt.Errorf("invalid shared Huffman model size")
	}
	m, err := parseModel(data, bits)
	if err != nil {
		return nil, err
	}
	return &ReusableModel{inner: m, bits: bits}, nil
}

// EncodeReferenced creates an SHR1 payload whose model is supplied by its
// enclosing container. SHR1 is deliberately not accepted by the ordinary
// registry decoder because model lookup is context-dependent.
func EncodeReferenced(samples []int32, bits, frameSamples int, modelBytes []byte, modelID uint32) ([]byte, error) {
	model, err := ParseReusableModel(modelBytes, bits)
	if err != nil {
		return nil, err
	}
	return model.EncodeReferenced(samples, frameSamples, modelID)
}

// EncodeReferenced uses the already validated dictionary for another chunk.
func (m *ReusableModel) EncodeReferenced(samples []int32, frameSamples int, modelID uint32) ([]byte, error) {
	if len(samples) < 1 || len(samples) > MaxSamples || frameSamples < 1 || frameSamples > MaxFrameSamples || modelID == 0 {
		return nil, fmt.Errorf("invalid referenced shared Huffman input")
	}
	bits := m.bits
	for _, value := range samples {
		if int64(value) < -(int64(1)<<(bits-1)) || int64(value) >= int64(1)<<(bits-1) {
			return nil, fmt.Errorf("referenced shared Huffman input out of range")
		}
	}
	frames, err := encodeFrames(samples, m.inner, bits, frameSamples)
	if err != nil {
		return nil, err
	}
	directorySize := headerSize + entrySize*len(frames)
	size := directorySize + 4
	for _, frame := range frames {
		size += len(frame.body)
	}
	out := make([]byte, directorySize, size)
	copy(out, "SHR1")
	out[4] = byte(bits)
	binary.LittleEndian.PutUint32(out[8:], uint32(len(samples)))
	binary.LittleEndian.PutUint32(out[12:], uint32(frameSamples))
	binary.LittleEndian.PutUint32(out[16:], uint32(len(frames)))
	binary.LittleEndian.PutUint32(out[20:], modelID)
	for index, frame := range frames {
		entry := headerSize + index*entrySize
		out[entry] = byte(frame.algo)
		binary.LittleEndian.PutUint32(out[entry+4:], uint32(frame.end-frame.start))
		binary.LittleEndian.PutUint32(out[entry+8:], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[entry+12:], uint32(len(frame.body)))
		out = append(out, frame.body...)
	}
	return binary.LittleEndian.AppendUint32(out, crc32.ChecksumIEEE(out)), nil
}

func ReferencedModelID(payload []byte) (uint32, error) { return ModelID(payload, true) }
func ModelID(payload []byte, verify bool) (uint32, error) {
	if len(payload) < headerSize+4 || string(payload[:4]) != "SHR1" || verify && crc32.ChecksumIEEE(payload[:len(payload)-4]) != binary.LittleEndian.Uint32(payload[len(payload)-4:]) {
		return 0, fmt.Errorf("invalid SHR1 payload")
	}
	id := binary.LittleEndian.Uint32(payload[20:24])
	if id == 0 {
		return 0, fmt.Errorf("invalid SHR1 model id")
	}
	return id, nil
}

// OpenReferenced validates SHR1 and its supplied model.
func OpenReferenced(payload []byte, bits, numSamples int, modelBytes []byte, modelID uint32) (*Decoder, error) {
	m, err := ParseReusableModel(modelBytes, bits)
	if err != nil {
		return nil, err
	}
	return OpenReferencedWithModel(payload, bits, numSamples, m, modelID)
}

// OpenReferencedWithModel validates the original SHR1 directory in place.
// The caller must keep payload immutable for the decoder's lifetime.
func OpenReferencedWithModel(payload []byte, bits, numSamples int, model *ReusableModel, modelID uint32) (*Decoder, error) {
	return OpenModelPayload(payload, bits, numSamples, model, modelID, true)
}
func OpenModelPayload(payload []byte, bits, numSamples int, model *ReusableModel, modelID uint32, verify bool) (*Decoder, error) {
	id, err := ModelID(payload, verify)
	if err != nil || id != modelID || model == nil || model.bits != bits || int(payload[4]) != bits || payload[5] != 0 || payload[6] != 0 || payload[7] != 0 || numSamples < 1 || numSamples > MaxSamples || len(payload) > maxPayloadBytes || uint64(binary.LittleEndian.Uint32(payload[8:12])) != uint64(numSamples) {
		return nil, fmt.Errorf("SHR1 model or shape mismatch")
	}
	capacity := int(binary.LittleEndian.Uint32(payload[12:16]))
	count := int(binary.LittleEndian.Uint32(payload[16:20]))
	directoryEnd := headerSize + count*entrySize
	if capacity < 1 || capacity > MaxFrameSamples || count < (numSamples+capacity-1)/capacity || count > maxFrames || count > numSamples || directoryEnd > len(payload)-4 {
		return nil, fmt.Errorf("invalid SHR1 directory")
	}
	d := &Decoder{payload: payload, model: model.inner, bits: bits, count: numSamples, frames: make([]frame, 0, count)}
	next, decoded := directoryEnd, 0
	for index := 0; index < count; index++ {
		entry := payload[headerSize+index*entrySize : headerSize+(index+1)*entrySize]
		algo := wire.Algo(entry[0])
		n := int(binary.LittleEndian.Uint32(entry[4:8]))
		offset, size := uint64(binary.LittleEndian.Uint32(entry[8:12])), uint64(binary.LittleEndian.Uint32(entry[12:16]))
		if entry[1] != 0 || entry[2] != 0 || entry[3] != 0 || (algo != wire.AlgoSharedHuffman && algo != wire.AlgoNone && algo != wire.AlgoDeltaBitPack && algo != wire.AlgoPredictiveRice) || n < 1 || n > capacity || decoded+n > numSamples || offset != uint64(next) || size == 0 || offset+size > uint64(len(payload)-4) {
			return nil, fmt.Errorf("invalid SHR1 frame")
		}
		d.frames = append(d.frames, frame{algo: algo, count: n, offset: next, size: int(size)})
		decoded += n
		next += int(size)
	}
	if decoded != numSamples || next != len(payload)-4 {
		return nil, fmt.Errorf("SHR1 trailing data")
	}
	return d, nil
}
