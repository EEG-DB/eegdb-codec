package bench_test

import (
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/eegdb/eegdb-codec/pkg/codec"
)

// Gate only uses past samples and the previous group's measured scalar size.
// A fixed margin compensates for optimistic empirical entropy on small samples.
func hxaWorthTraining(past []int32, previousBPS float64) bool {
	if len(past) < 2 || previousBPS <= 0 {
		return false
	}
	count := min(2048, len(past)-1)
	hist := make(map[int64]uint64)
	for i := 0; i < count; i++ {
		j := 1 + i*(len(past)-2)/max(1, count-1)
		hist[int64(past[j])-int64(past[j-1])]++
	}
	return histogramEntropy(hist)+0.75 < previousBPS
}

func hxaAdaptiveBundle(selector *codec.AdaptiveSelector, channels [][]int32, ids []uint16, profiles []codec.AdaptiveProfile, rate float64, sourceBits int, scalar []hxaRecord) ([]hxaRecord, error) {
	budget := 0
	for _, r := range scalar {
		budget += len(r.body)
	}
	var bundle codec.BundleEncoding
	var decided bool
	var err error
	if sourceBits == 16 {
		v := make([][]int16, len(channels))
		for ch := range channels {
			v[ch] = make([]int16, len(channels[ch]))
			for i, x := range channels[ch] {
				v[ch][i] = int16(x)
			}
		}
		bundle, decided, err = selector.TryCachedBundleInt16WithProfiles(ids, v, profiles, rate, budget)
		if err == nil && !decided {
			bundle, err = selector.ExploreBundleInt16WithProfiles(ids, v, profiles, rate, budget)
		}
	} else {
		bundle, decided, err = selector.TryCachedBundleInt24WithProfiles(ids, channels, profiles, rate, budget)
		if err == nil && !decided {
			bundle, err = selector.ExploreBundleInt24WithProfiles(ids, channels, profiles, rate, budget)
		}
	}
	if err != nil {
		return nil, err
	}
	if !bundle.Used {
		return scalar, nil
	}
	body := make([]byte, 0, len(channels)*codec.BundleChannelDescSize+len(bundle.Payload))
	for ch := range channels {
		body = append(body, codec.SerializeBundleChannelDesc(codec.BundleChannelDesc{ChannelIndex: uint16(ch)})...)
	}
	body = append(body, bundle.Payload...)
	records := []hxaRecord{{kind: 3, algo: byte(bundle.Algo), sourceBits: byte(sourceBits), model: uint32(len(channels)), count: uint32(len(channels[0])), body: body}}
	if hxaSize(records) < hxaSize(scalar) {
		return records, nil
	}
	return scalar, nil
}

// Immutable archive + bounded FIFO cache. Data/model CRCs remain checked on
// every lookup; only rebuilding the Huffman tree is avoided on a cache hit.
type hxaCachedReader struct {
	archive      []byte
	models       map[uint32]*huffModel
	order        []uint32
	capacity     int
	hits, misses int
}

func (r *hxaCachedReader) read(id uint32, ch int) ([]int32, error) {
	record, err := hxaReadRecord(r.archive, id)
	if err != nil {
		return nil, err
	}
	if record.kind != 1 {
		return decodeHXAChannel(r.archive, id, ch)
	}
	model, err := hxaReadRecord(r.archive, record.model)
	if err != nil {
		return nil, err
	}
	if model.kind != 0 || model.sourceBits != record.sourceBits || record.count == 0 || record.count > 1<<20 || (record.sourceBits != 16 && record.sourceBits != 24) {
		return nil, fmt.Errorf("invalid model or shape")
	}
	decoder := r.models[record.model]
	if decoder == nil {
		r.misses++
		decoder, err = readHuffman(model.body)
		if err != nil {
			return nil, err
		}
		if r.capacity > 0 {
			if r.models == nil {
				r.models = make(map[uint32]*huffModel)
			}
			if len(r.order) >= r.capacity {
				delete(r.models, r.order[0])
				r.order = r.order[1:]
			}
			r.models[record.model] = decoder
			r.order = append(r.order, record.model)
		}
	} else {
		r.hits++
	}
	if len(record.body) < 8 || binary.LittleEndian.Uint32(record.body) != record.count {
		return nil, fmt.Errorf("invalid data count")
	}
	values, err := decoder.decode(record.body, true)
	if err != nil {
		return nil, err
	}
	if len(values) != int(record.count) {
		return nil, fmt.Errorf("count mismatch")
	}
	return values, nil
}

func TestHXAModelCacheEvictionAndIntegrity(t *testing.T) {
	samples := []int32{1, 2, 3, 3, -400, 6}
	model := trainHuffman(huffSymbols(samples, true))
	payload, _ := model.encode(samples, true)
	records := []hxaRecord{
		{kind: 0, sourceBits: 16, body: model.marshal()},
		{kind: 0, sourceBits: 16, body: model.marshal()},
		{kind: 1, sourceBits: 16, model: 0, count: uint32(len(samples)), body: payload},
		{kind: 1, sourceBits: 16, model: 1, count: uint32(len(samples)), body: payload},
	}
	archive := marshalHXA(records)
	reader := hxaCachedReader{archive: archive, capacity: 1}
	for _, id := range []uint32{2, 2, 3, 2} {
		got, err := reader.read(id, 0)
		if err != nil || !equalInt32(samples, got) {
			t.Fatal("cache round trip", err)
		}
		if len(reader.models) > 1 {
			t.Fatal("cache capacity exceeded")
		}
	}
	if reader.hits != 1 || reader.misses != 3 {
		t.Fatalf("cache hits=%d misses=%d", reader.hits, reader.misses)
	}
	// The cached tree must not bypass validation of its stored model record.
	offset := binary.LittleEndian.Uint32(archive[12:])
	archive[int(offset)+16] ^= 1
	if _, err := reader.read(2, 0); err == nil {
		t.Fatal("cached corrupt model accepted")
	}
	reader = hxaCachedReader{archive: marshalHXA(records), capacity: 0}
	for i := 0; i < 2; i++ {
		if _, err := reader.read(2, 0); err != nil {
			t.Fatal(err)
		}
	}
	if len(reader.models) != 0 || reader.misses != 2 {
		t.Fatal("disabled cache retains models")
	}
}
