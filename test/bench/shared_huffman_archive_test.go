package bench_test

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

// HXA1 is a test-only indexed container, not an EEGDB wire format.
// Header: magic/count. Index: ID/offset/length, each uint32.
// Record: kind/algorithm/sourceBits/reserved, modelID/count/CRC32, payload.
// Model IDs resolve directly through the index: no earlier chunk is decoded.
const hxaRecordOverhead = 12 + 16

type hxaRecord struct {
	kind, algo, sourceBits byte
	model, count           uint32
	body                   []byte
}

func marshalHXA(records []hxaRecord) []byte {
	out := make([]byte, 8+12*len(records))
	copy(out, "HXA1")
	binary.LittleEndian.PutUint32(out[4:], uint32(len(records)))
	for id, r := range records {
		idx := 8 + 12*id
		binary.LittleEndian.PutUint32(out[idx:], uint32(id))
		binary.LittleEndian.PutUint32(out[idx+4:], uint32(len(out)))
		binary.LittleEndian.PutUint32(out[idx+8:], uint32(16+len(r.body)))
		header := make([]byte, 16)
		header[0], header[1], header[2] = r.kind, r.algo, r.sourceBits
		binary.LittleEndian.PutUint32(header[4:], r.model)
		binary.LittleEndian.PutUint32(header[8:], r.count)
		crc := crc32.NewIEEE()
		crc.Write(header[:12])
		crc.Write(r.body)
		binary.LittleEndian.PutUint32(header[12:], crc.Sum32())
		out = append(out, header...)
		out = append(out, r.body...)
	}
	return out
}

func hxaReadRecord(archive []byte, id uint32) (hxaRecord, error) {
	if len(archive) < 8 || string(archive[:4]) != "HXA1" {
		return hxaRecord{}, fmt.Errorf("bad archive")
	}
	n := uint64(binary.LittleEndian.Uint32(archive[4:]))
	if uint64(id) >= n || 8+12*n > uint64(len(archive)) {
		return hxaRecord{}, fmt.Errorf("bad index")
	}
	i := 8 + 12*int(id)
	if binary.LittleEndian.Uint32(archive[i:]) != id {
		return hxaRecord{}, fmt.Errorf("index ID mismatch")
	}
	offset, length := uint64(binary.LittleEndian.Uint32(archive[i+4:])), uint64(binary.LittleEndian.Uint32(archive[i+8:]))
	if length < 16 || offset < 8+12*n || offset+length > uint64(len(archive)) {
		return hxaRecord{}, fmt.Errorf("bad record span")
	}
	data := archive[offset : offset+length]
	crc := crc32.NewIEEE()
	crc.Write(data[:12])
	crc.Write(data[16:])
	if crc.Sum32() != binary.LittleEndian.Uint32(data[12:]) {
		return hxaRecord{}, fmt.Errorf("record CRC mismatch")
	}
	return hxaRecord{kind: data[0], algo: data[1], sourceBits: data[2], model: binary.LittleEndian.Uint32(data[4:]), count: binary.LittleEndian.Uint32(data[8:]), body: data[16:]}, nil
}

func decodeHXA(archive []byte, id uint32) ([]int32, error) {
	r, err := hxaReadRecord(archive, id)
	if err != nil {
		return nil, err
	}
	if r.count == 0 || r.count > 1<<20 || (r.sourceBits != 16 && r.sourceBits != 24) {
		return nil, fmt.Errorf("invalid sample shape")
	}
	switch r.kind {
	case 1:
		model, err := hxaReadRecord(archive, r.model)
		if err != nil {
			return nil, err
		}
		if model.kind != 0 || model.sourceBits != r.sourceBits {
			return nil, fmt.Errorf("invalid model reference")
		}
		decoder, err := readHuffman(model.body)
		if err != nil {
			return nil, err
		}
		if len(r.body) < 8 || binary.LittleEndian.Uint32(r.body) != r.count {
			return nil, fmt.Errorf("sample count mismatch")
		}
		return decoder.decode(r.body, true)
	case 2:
		if r.sourceBits == 24 {
			return codec.DecodeInt32Samples(r.body, wire.Algo(r.algo), int(r.count))
		}
		values, err := codec.DecodeInt16Samples(r.body, wire.Algo(r.algo), int(r.count))
		if err != nil {
			return nil, err
		}
		out := make([]int32, len(values))
		for i, v := range values {
			out[i] = int32(v)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("not a data record")
	}
}

func TestHXAIndependentReadAndCorruption(t *testing.T) {
	samples := []int32{5, 6, 6, 7, -3000, 9}
	m := trainHuffman(huffSymbols(samples, true))
	payload, _ := m.encode(samples, true)
	records := []hxaRecord{{kind: 0, sourceBits: 16, body: m.marshal()}, {kind: 1, sourceBits: 16, model: 0, count: uint32(len(samples)), body: payload}}
	archive := marshalHXA(records)
	got, err := decodeHXA(archive, 1)
	if err != nil || !equalInt32(samples, got) {
		t.Fatal("independent read", err)
	}
	corrupt := append([]byte(nil), archive...)
	corrupt[len(corrupt)-1] ^= 1
	if _, err := decodeHXA(corrupt, 1); err == nil {
		t.Fatal("payload corruption accepted")
	}
	corrupt = append([]byte(nil), archive...)
	offset := binary.LittleEndian.Uint32(corrupt[12:])
	corrupt[int(offset)+16] ^= 1
	if _, err := decodeHXA(corrupt, 1); err == nil {
		t.Fatal("model corruption accepted")
	}
	records[1].model = 1
	if _, err := decodeHXA(marshalHXA(records), 1); err == nil {
		t.Fatal("invalid model reference accepted")
	}
	for _, cut := range []int{0, 7, 20, len(archive) - 1} {
		if _, err := decodeHXA(archive[:cut], 1); err == nil {
			t.Fatal("truncated archive accepted")
		}
	}
}

// Each group uses only its preceding 32 seconds to train, then freezes the
// model for 64 seconds. A group is committed only if its actual byte savings
// pay for the entire new model record and index entry. Baseline chunks retain
// their existing algorithm and payload. This needs at most 64 seconds of data
// buffering, not access to the rest of the recording.
func TestRealEDFSharedHuffmanArchive(t *testing.T) {
	dir := os.Getenv("EEGDB_BENCH_EDF_DIR")
	if dir == "" {
		t.Skip("set EEGDB_BENCH_EDF_DIR")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.edf"))
	if err != nil || len(paths) == 0 {
		t.Fatal("no EDF files", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			channels, sourceBits, rate, err := readDigitalEDF(path)
			if err != nil {
				t.Fatal(err)
			}
			step := max(1, int(math.Round(rate)))
			var records []hxaRecord
			type target struct {
				id                  uint32
				channel, start, end int
			}
			var targets []target
			var baselineTotal int64 = 8
			var used, fallback, modelCount int
			var encoding time.Duration
			for ch, channel := range channels {
				selector := codec.NewAdaptiveSelector(1, codec.BlockCodecSmallest)
				var active *huffModel
				var activeID uint32
				for groupStart := 0; groupStart < len(channel); {
					groupEnd := min(groupStart+64*step, len(channel))
					if groupStart == 0 {
						groupEnd = min(32*step, len(channel))
					}
					begin := time.Now()
					var model *huffModel
					if groupStart >= 32*step {
						model = trainHuffman(huffSymbols(channel[groupStart-32*step:groupStart], true))
					}
					var baseline, proposed, reused []hxaRecord
					var savings, reuseSavings int
					for start := groupStart; start < groupEnd; start += step {
						end := min(start+step, groupEnd)
						samples := channel[start:end]
						var result codec.AdaptiveEncoding
						if sourceBits == 16 {
							v := make([]int16, len(samples))
							for i, x := range samples {
								v[i] = int16(x)
							}
							result, err = selector.EncodeInt16(uint64(ch), v, rate)
						} else {
							result, err = selector.EncodeInt24(uint64(ch), samples, rate)
						}
						if err != nil {
							t.Fatal(err)
						}
						r := hxaRecord{kind: 2, algo: byte(result.Algo), sourceBits: byte(sourceBits), count: uint32(len(samples)), body: result.Payload}
						baseline = append(baseline, r)
						baselineTotal += int64(len(r.body) + hxaRecordOverhead)
						old := r
						if active != nil {
							body, _ := active.encode(samples, true)
							if len(body) < len(r.body) {
								reuseSavings += len(r.body) - len(body)
								old = hxaRecord{kind: 1, sourceBits: byte(sourceBits), model: activeID, count: r.count, body: body}
							}
						}
						reused = append(reused, old)
						if model != nil {
							body, _ := model.encode(samples, true)
							if len(body) < len(r.body) {
								savings += len(r.body) - len(body)
								r = hxaRecord{kind: 1, sourceBits: byte(sourceBits), count: r.count, body: body}
							}
						}
						proposed = append(proposed, r)
					}
					chosen := baseline
					if reuseSavings > 0 {
						chosen = reused
					}
					if model != nil {
						tree := model.marshal()
						if savings > reuseSavings+len(tree)+hxaRecordOverhead {
							modelID := uint32(len(records))
							active, activeID = model, modelID
							records = append(records, hxaRecord{kind: 0, sourceBits: byte(sourceBits), body: tree})
							modelCount++
							chosen = proposed
							for i := range chosen {
								if chosen[i].kind == 1 {
									chosen[i].model = modelID
								}
							}
						}
					}
					for i, r := range chosen {
						start := groupStart + i*step
						targets = append(targets, target{uint32(len(records)), ch, start, min(start+step, groupEnd)})
						records = append(records, r)
						if r.kind == 1 {
							used++
						} else {
							fallback++
						}
					}
					encoding += time.Since(begin)
					groupStart = groupEnd
				}
			}
			archive := marshalHXA(records)
			if int64(len(archive)) > baselineTotal {
				t.Fatal("archive exceeds framed scalar baseline")
			}
			// Fresh model lookup on every read; random order never relies on cached
			// decoder state or having read the training prefix/model record earlier.
			order := rand.New(rand.NewSource(17)).Perm(len(targets))
			begin := time.Now()
			for _, index := range order {
				target := targets[index]
				got, err := decodeHXA(archive, target.id)
				if err != nil || !equalInt32(channels[target.channel][target.start:target.end], got) {
					t.Fatalf("random read id=%d: %v", target.id, err)
				}
			}
			decoding := time.Since(begin)
			n := float64(len(channels) * len(channels[0]))
			rawBytes := n * float64(sourceBits/8)
			t.Logf("baseline=%d B archive=%d B bps=%.4f saving=%.2f%% models=%d huffman=%d fallback=%d encode=%.2f MB/s random-decode-cold-model=%.2f MB/s", baselineTotal, len(archive), 8*float64(len(archive))/n, 100*(1-float64(len(archive))/float64(baselineTotal)), modelCount, used, fallback, rawBytes/encoding.Seconds()/1e6, rawBytes/decoding.Seconds()/1e6)
		})
	}
}
