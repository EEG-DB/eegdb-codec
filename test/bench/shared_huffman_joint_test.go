package bench_test

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
)

func hxaSize(records []hxaRecord) int {
	total := 0
	for _, r := range records {
		total += hxaRecordOverhead + len(r.body)
	}
	return total
}

// Bundles include a descriptor per channel and one indexed record. Return the
// smallest measured representation, using the same candidates on both sides
// of the experiment, so bundle search gains cannot be attributed to Huffman.
func hxaBundleBaseline(channels [][]int32, ids []uint16, rate float64, sourceBits int, scalar []hxaRecord) ([]hxaRecord, error) {
	best := scalar
	var channels16 [][]int16
	if sourceBits == 16 {
		channels16 = make([][]int16, len(channels))
		for ch := range channels {
			channels16[ch] = make([]int16, len(channels[ch]))
			for i, v := range channels[ch] {
				channels16[ch][i] = int16(v)
			}
		}
	}
	for _, algo := range []wire.Algo{wire.AlgoMultiChannelRice, wire.AlgoGraphRice, wire.AlgoMultiChannelFLAC} {
		if algo == wire.AlgoMultiChannelFLAC && len(channels) > 8 {
			continue
		}
		var payload []byte
		var err error
		if sourceBits == 16 {
			switch algo {
			case wire.AlgoMultiChannelRice:
				payload, err = codec.EncodeMCRiceInt16(channels16, ids, rate)
			case wire.AlgoGraphRice:
				payload, err = codec.EncodeGraphRiceInt16(channels16, ids, rate)
			case wire.AlgoMultiChannelFLAC:
				payload, err = codec.EncodeMCFBInt16(channels16, ids, rate)
			}
		} else {
			switch algo {
			case wire.AlgoMultiChannelRice:
				payload, err = codec.EncodeMCRiceInt24(channels, ids, rate)
			case wire.AlgoGraphRice:
				payload, err = codec.EncodeGraphRiceInt24(channels, ids, rate)
			case wire.AlgoMultiChannelFLAC:
				payload, err = codec.EncodeMCFBInt24(channels, ids, rate)
			}
		}
		if err != nil {
			return nil, err
		}
		body := make([]byte, 0, len(channels)*codec.BundleChannelDescSize+len(payload))
		for ch := range channels {
			body = append(body, codec.SerializeBundleChannelDesc(codec.BundleChannelDesc{ChannelIndex: uint16(ch)})...)
		}
		body = append(body, payload...)
		candidate := []hxaRecord{{kind: 3, algo: byte(algo), sourceBits: byte(sourceBits), model: uint32(len(channels)), count: uint32(len(channels[0])), body: body}}
		if hxaSize(candidate) < hxaSize(best) {
			best = candidate
		}
	}
	return best, nil
}

func decodeHXAChannel(archive []byte, id uint32, channel int) ([]int32, error) {
	r, err := hxaReadRecord(archive, id)
	if err != nil {
		return nil, err
	}
	if r.kind != 3 {
		return decodeHXA(archive, id)
	}
	if channel < 0 || uint32(channel) >= r.model || r.model > 65535 || r.count == 0 || r.count > 1<<20 {
		return nil, fmt.Errorf("invalid bundle shape")
	}
	descBytes := int(r.model) * codec.BundleChannelDescSize
	if len(r.body) < descBytes {
		return nil, fmt.Errorf("truncated descriptors")
	}
	desc, err := codec.ParseBundleChannelDesc(r.body[channel*codec.BundleChannelDescSize : (channel+1)*codec.BundleChannelDescSize])
	if err != nil {
		return nil, err
	}
	if int(desc.ChannelIndex) != channel {
		return nil, fmt.Errorf("invalid channel descriptor")
	}
	payload := r.body[descBytes:]
	if r.sourceBits == 16 {
		var values []int16
		switch wire.Algo(r.algo) {
		case wire.AlgoMultiChannelRice:
			values, err = codec.DecodeMCRiceInt16Channel(payload, channel, 0, int(r.count))
		case wire.AlgoGraphRice:
			values, err = codec.DecodeGraphRiceInt16Channel(payload, channel, 0, int(r.count))
		case wire.AlgoMultiChannelFLAC:
			values, err = codec.DecodeMCFBInt16Channel(payload, channel, 0, int(r.count))
		default:
			return nil, fmt.Errorf("invalid bundle algorithm")
		}
		if err != nil {
			return nil, err
		}
		out := make([]int32, len(values))
		for i, v := range values {
			out[i] = int32(v)
		}
		return out, nil
	}
	if r.sourceBits != 24 {
		return nil, fmt.Errorf("invalid source width")
	}
	switch wire.Algo(r.algo) {
	case wire.AlgoMultiChannelRice:
		return codec.DecodeMCRiceInt24Channel(payload, channel, 0, int(r.count))
	case wire.AlgoGraphRice:
		return codec.DecodeGraphRiceInt24Channel(payload, channel, 0, int(r.count))
	case wire.AlgoMultiChannelFLAC:
		return codec.DecodeMCFBInt24Channel(payload, channel, 0, int(r.count))
	default:
		return nil, fmt.Errorf("invalid bundle algorithm")
	}
}

func TestHXABundleIndependentRead(t *testing.T) {
	channels := make([][]int32, 2)
	for ch := range channels {
		channels[ch] = make([]int32, 257)
		for i := range channels[ch] {
			channels[ch][i] = int32(i/3 + ch)
		}
	}
	for _, sourceBits := range []int{16, 24} {
		baseline := []hxaRecord{{kind: 2, body: make([]byte, 10000)}}
		selected, err := hxaBundleBaseline(channels, []uint16{0, 1}, 256, sourceBits, baseline)
		if err != nil || len(selected) != 1 || selected[0].kind != 3 {
			t.Fatal("bundle selection", err)
		}
		archive := marshalHXA(selected)
		for _, ch := range []int{1, 0} {
			got, err := decodeHXAChannel(archive, 0, ch)
			if err != nil || !equalInt32(channels[ch], got) {
				t.Fatal("bundle random read", err)
			}
		}
		for _, ch := range []int{-1, 2} {
			if _, err := decodeHXAChannel(archive, 0, ch); err == nil {
				t.Fatal("invalid channel accepted")
			}
		}
		archive[len(archive)-1] ^= 1
		if _, err := decodeHXAChannel(archive, 0, 0); err == nil {
			t.Fatal("corrupt bundle accepted")
		}
	}
}

func TestRealEDFSharedHuffmanJoint(t *testing.T) {
	fast := os.Getenv("EEGDB_HUFFMAN_JOINT_FAST") == "1"
	audited := os.Getenv("EEGDB_HUFFMAN_BUNDLE_AUDIT") == "1"
	if audited {
		fast = true
	}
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
			nch := len(channels)
			ids := make([]uint16, nch)
			for i := range ids {
				ids[i] = uint16(i)
			}
			selector := codec.NewAdaptiveSelector(1, codec.BlockCodecSmallest)
			bundleAudit := hxaBundleAudit{}
			active := make([]*huffModel, nch)
			activeID := make([]uint32, nch)
			previousBPS := make([]float64, nch)
			trainingAttempts, trainingSkipped := 0, 0
			var records []hxaRecord
			type target struct {
				id             uint32
				ch, start, end int
			}
			var targets []target
			baselineTotal := 8
			huffmanChunks, modelCount, bundles, baselineBundles := 0, 0, 0, 0
			var trainingTime, scalarTime, huffmanTime, bundleTime time.Duration
			begin := time.Now()
			for groupStart := 0; groupStart < len(channels[0]); {
				groupEnd := min(groupStart+64*step, len(channels[0]))
				if groupStart == 0 {
					groupEnd = min(32*step, len(channels[0]))
				}
				fresh := make([]*huffModel, nch)
				trees := make([][]byte, nch)
				if groupStart >= 32*step {
					for ch := range channels {
						stageStart := time.Now()
						if fast && ((active[ch] != nil && (groupStart/step-32)%256 != 0) || !hxaWorthTraining(channels[ch][groupStart-32*step:groupStart], previousBPS[ch])) {
							trainingSkipped++
							trainingTime += time.Since(stageStart)
							continue
						}
						trainingAttempts++
						fresh[ch] = trainHuffman(huffSymbols(channels[ch][groupStart-32*step:groupStart], true))
						trees[ch] = fresh[ch].marshal()
						trainingTime += time.Since(stageStart)
					}
				}
				var baseline, old, newModel, withBundles []([]hxaRecord)
				oldSaving, newSaving := make([]int, nch), make([]int, nch)
				scalarSizes := make([]int, nch)
				for start := groupStart; start < groupEnd; start += step {
					end := min(start+step, groupEnd)
					scalar := make([]hxaRecord, nch)
					profiles := make([]codec.AdaptiveProfile, nch)
					older := make([]hxaRecord, nch)
					newer := make([]hxaRecord, nch)
					chunk := sliceInt24Channels(channels, start, end)
					for ch, samples := range chunk {
						stageStart := time.Now()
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
						scalarTime += time.Since(stageStart)
						profiles[ch] = result.Profile
						scalarSizes[ch] += len(result.Payload)
						stageStart = time.Now()
						r := hxaRecord{kind: 2, algo: byte(result.Algo), sourceBits: byte(sourceBits), count: uint32(len(samples)), body: result.Payload}
						scalar[ch], older[ch], newer[ch] = r, r, r
						if active[ch] != nil {
							body, _ := active[ch].encode(samples, true)
							if len(body) < len(r.body) {
								oldSaving[ch] += len(r.body) - len(body)
								older[ch] = hxaRecord{kind: 1, sourceBits: byte(sourceBits), model: activeID[ch], count: r.count, body: body}
							}
						}
						if fresh[ch] != nil {
							body, _ := fresh[ch].encode(samples, true)
							if len(body) < len(r.body) {
								newSaving[ch] += len(r.body) - len(body)
								newer[ch] = hxaRecord{kind: 1, sourceBits: byte(sourceBits), model: math.MaxUint32 - uint32(ch), count: r.count, body: body}
							}
						}
						huffmanTime += time.Since(stageStart)
					}
					stageStart := time.Now()
					var best []hxaRecord
					if audited {
						if bundleAudit.skipForReusedModel(scalar, older) {
							best = scalar
						} else {
							best, err = bundleAudit.encode(chunk, ids, rate, sourceBits, scalar)
						}
					} else if fast {
						best, err = hxaAdaptiveBundle(selector, chunk, ids, profiles, rate, sourceBits, scalar)
					} else {
						best, err = hxaBundleBaseline(chunk, ids, rate, sourceBits, scalar)
					}
					bundleTime += time.Since(stageStart)
					if err != nil {
						t.Fatal(err)
					}
					if best[0].kind == 3 {
						baselineBundles++
					}
					baseline = append(baseline, best)
					old = append(old, older)
					newModel = append(newModel, newer)
				}
				for ch, size := range scalarSizes {
					previousBPS[ch] = 8 * float64(size) / float64(groupEnd-groupStart)
				}
				chooseNew := make([]bool, nch)
				for ch := range channels {
					chooseNew[ch] = fresh[ch] != nil && newSaving[ch] > oldSaving[ch]+len(trees[ch])+hxaRecordOverhead
				}
				usedNew := make([]bool, nch)
				baseSize, candidateSize := 0, 0
				for window := range baseline {
					mixed := append([]hxaRecord(nil), old[window]...)
					for ch := range mixed {
						if chooseNew[ch] {
							mixed[ch] = newModel[window][ch]
						}
					}
					best := baseline[window]
					if hxaSize(mixed) < hxaSize(best) {
						best = mixed
					}
					withBundles = append(withBundles, best)
					baseSize += hxaSize(baseline[window])
					candidateSize += hxaSize(best)
					if best[0].kind != 3 {
						for ch, r := range best {
							if r.kind == 1 && chooseNew[ch] {
								usedNew[ch] = true
							}
						}
					}
				}
				for ch, used := range usedNew {
					if used {
						candidateSize += len(trees[ch]) + hxaRecordOverhead
					}
				}
				baselineTotal += baseSize
				chosen := baseline
				if candidateSize < baseSize {
					chosen = withBundles
					for ch, used := range usedNew {
						if used {
							active[ch], activeID[ch] = fresh[ch], uint32(len(records))
							records = append(records, hxaRecord{kind: 0, sourceBits: byte(sourceBits), body: trees[ch]})
							modelCount++
						}
					}
					for w := range chosen {
						if chosen[w][0].kind != 3 {
							for ch := range chosen[w] {
								r := &chosen[w][ch]
								if r.kind == 1 && chooseNew[ch] {
									r.model = activeID[ch]
								}
							}
						}
					}
				}
				for window, selected := range chosen {
					start := groupStart + window*step
					end := min(start+step, groupEnd)
					if selected[0].kind == 3 {
						id := uint32(len(records))
						records = append(records, selected[0])
						bundles++
						for ch := range channels {
							targets = append(targets, target{id, ch, start, end})
						}
					} else {
						for ch, r := range selected {
							id := uint32(len(records))
							records = append(records, r)
							targets = append(targets, target{id, ch, start, end})
							if r.kind == 1 {
								huffmanChunks++
							}
						}
					}
				}
				groupStart = groupEnd
			}
			archive := marshalHXA(records)
			elapsed := time.Since(begin)
			if len(archive) > baselineTotal {
				t.Fatal("joint archive exceeds identical framed bundle baseline")
			}
			begin = time.Now()
			order := rand.New(rand.NewSource(19)).Perm(len(targets))
			for _, i := range order {
				x := targets[i]
				got, err := decodeHXAChannel(archive, x.id, x.ch)
				if err != nil || !equalInt32(channels[x.ch][x.start:x.end], got) {
					t.Fatalf("id=%d ch=%d: %v", x.id, x.ch, err)
				}
			}
			decoding := time.Since(begin)
			reader := hxaCachedReader{archive: archive, capacity: 128}
			begin = time.Now()
			for _, i := range order {
				x := targets[i]
				got, err := reader.read(x.id, x.ch)
				if err != nil || !equalInt32(channels[x.ch][x.start:x.end], got) {
					t.Fatalf("cached random read id=%d: %v", x.id, err)
				}
			}
			cachedDecoding := time.Since(begin)
			n := float64(nch * len(channels[0]))
			raw := n * float64(sourceBits/8)
			t.Logf("baseline=%d B joint=%d B bps=%.4f saving=%.2f%% models=%d huffman-chunks=%d bundles=%d baseline-bundles=%d encode=%.2f MB/s cold-random-decode=%.2f MB/s", baselineTotal, len(archive), 8*float64(len(archive))/n, 100*(1-float64(len(archive))/float64(baselineTotal)), modelCount, huffmanChunks, bundles, baselineBundles, raw/elapsed.Seconds()/1e6, raw/decoding.Seconds()/1e6)
			t.Logf("stages training=%v scalar=%v huffman=%v bundle=%v", trainingTime, scalarTime, huffmanTime, bundleTime)
			t.Logf("fast=%v trained=%d skipped=%d cached-random-decode=%.2f MB/s model-cache hits=%d misses=%d resident=%d", fast, trainingAttempts, trainingSkipped, raw/cachedDecoding.Seconds()/1e6, reader.hits, reader.misses, len(reader.models))
			if audited {
				t.Logf("bundle audits=%d reused=%d skipped-for-huffman=%d encode-attempts=%d", bundleAudit.audits, bundleAudit.reuses, bundleAudit.skipped, bundleAudit.encodes)
			}
		})
	}
}
