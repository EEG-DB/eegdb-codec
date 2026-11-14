# Shared Huffman selection experiments

Recordings: local `RealData/真实脑电`, original digital samples, one-second
chunks. These are test-only HXA1 archives, not production EEGDB files.

Both policies include the training prefix, serialized models, CRC record
headers, record indexes and bundle descriptors. Channel/time-to-record mapping
remains external. The exhaustive baseline measures all eligible bundles; the
fast policy uses the existing adaptive bundle selector. Each policy guarantees
no archive growth relative to its own identically framed baseline, not to the
other policy's baseline.

| Recording | Exhaustive joint bytes | Fast joint bytes | Fast size change |
|---|---:|---:|---:|
| S001 | 19,000,260 | 19,060,743 | +0.32% |
| close_eyes | 1,041,422 | 1,075,299 | +3.26% |
| dance | 1,945,801 | 1,994,775 | +2.52% |
| poetry | 1,706,255 | 1,718,478 | +0.72% |
| unstoppable | 1,794,196 | 1,874,242 | +4.46% |

S001's exhaustive baseline without Huffman was 27,166,307 bytes. The fast joint
archive is 29.84% smaller than that baseline. The fast policy's own weaker
baseline was 30,055,381 bytes; its 36.58% saving must not be confused with the
29.84% comparison against exhaustive bundles.

Diagnostic throughput on Ryzen 7 6800U:

- Exhaustive S001 encode: 4.27 MB/s. Stage times: bundle 4.96 s, Huffman 1.84 s,
  scalar 0.62 s, training 0.24 s.
- Fast S001 encode over three repetitions: 10.40, 10.79, 10.99 MB/s. All three
  archives were exactly 19,060,743 bytes.
- Fast S001 cold random decode: 18.70–18.95 MB/s. With an initially empty
  128-model FIFO cache: 47.43–47.47 MB/s; 64 misses and 101,065 hits.
- Fast model training: 448 attempts, 1,152 skipped; 64 transmitted tables.
  All four INT24 recordings skipped Huffman training and retained ordinary
  scalar/bundle representations.

Timing includes candidate work and archive serialization; input file I/O is
excluded. Decode includes random scheduling, CRC checks, decoding and equality
checks. These are accumulated test timings, not Go benchmark measurements or
directly comparable to production throughput.

Reproduce with:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanJoint$' -v -count=1

EEGDB_HUFFMAN_JOINT_FAST=1 EEGDB_BENCH_EDF_DIR=/path/to/recordings \
  go test ./test/bench -run '^TestRealEDFSharedHuffmanJoint$' -v -count=1

EEGDB_HUFFMAN_JOINT_FAST=1 EEGDB_BENCH_EDF_DIR=/path/to/recordings \
  go test ./test/bench -run '^TestRealEDFSharedHuffmanJoint$/S001' -v -count=3
```

Every channel/window passed exact reconstruction in shuffled order, both with
and without the model cache. Focused tests cover cache capacity/eviction,
disabled caching, corruption even on cache hits, invalid model references,
truncation and bundle channel bounds. Production format registration and
application storage integration remain pending.

## Measured-benefit bundle audit

Set `EEGDB_HUFFMAN_BUNDLE_AUDIT=1` for `TestRealEDFSharedHuffmanJoint`.
This enables fast Huffman training, periodic measured bundle selection, early
audits on benefit drift, and guarded skips when reused Huffman models already
beat the expected bundle size. All output channels/windows passed random
reconstruction with and without the model cache.

| Recording | Audited joint bytes | Change vs exhaustive joint | Encode MB/s |
|---|---:|---:|---:|
| S001 | 19,006,981 | +0.035% | 12.40 |
| close_eyes | 1,044,784 | +0.323% | 10.41 |
| dance | 1,946,050 | +0.013% | 9.63 |
| poetry | 1,706,255 | 0% | 10.52 |
| unstoppable | 1,795,714 | +0.085% | 10.11 |

S001 used 64 models and skipped bundle encoding in 1,332 windows. It performed
185 full bundle audits and 468 bundle encode attempts, compared with 3,230
attempts for exhaustive encoding of two bundles per window. Its bundle stage
fell from about 4.96 s to 0.82 s. Cached random decode measured 41.06 MB/s;
remaining bundle windows are more expensive to read than scalar/Huffman ones.
Three additional S001 runs produced exactly 19,006,981 bytes each. Encoding
measured 12.02, 12.68 and 12.30 MB/s; cached random decoding measured 40.69,
40.71 and 38.84 MB/s. Audit/skip/encode counts were identical on all runs.

These sizes are measured results, not guaranteed bounds against exhaustive
search on unseen recordings. The policy's own fallback baseline also changes
when bundle encoding is skipped; do not compare saving percentages between
policies. All results remain experimental and do not change production
defaults.

## Formal SHF1 implementation

The formal API uses self-contained per-channel grouped payloads, not HXA1.
`TestRealEDFSharedHuffmanProduction` compares 64-second groups with identical
ordinary Smallest grouped baselines, including all model/directory/CRC costs.

| Recording | Ordinary grouped bytes | SHF1-selected bytes |
|---|---:|---:|
| S001 | 24,708,617 | 18,459,739 |
| close_eyes | 1,063,725 | 1,063,725 |
| dance | 2,015,954 | 2,015,954 |
| poetry | 1,841,263 | 1,841,263 |
| unstoppable | 1,783,668 | 1,783,668 |

S001 saves 25.29% and uses SHF1 in 1,659 groups (5 fallbacks). Every sample
round-trips and cached ranges crossing frame boundaries match original values.

Go benchmark, first S001 channel's first 64 seconds, 200ms × 3: encode including
baseline comparison 8.09–8.81 MB/s, payload 11,471 bytes; cold 160-sample range
26.1–27.2 µs; prepared reader 4.61–4.73 µs (67.6–69.4 MB/s, int32 output
represented using the original INT16 byte width). These are not full-record
or multi-channel throughput numbers.

Storage end-to-end test `TestRealEDFSharedHuffmanImport` imports the entire S001
file twice with identical automatic 60-second windows and Smallest bundle
selection, using four-second SHF1 frames. Ordinary SSTable: 24,846,542 bytes;
opted-in shared-model storage: 15,218,641 bytes, a 38.75% reduction. Both have 27 blocks and 64
channels. All samples of all channels were compared exactly. Observed import
times were about 0.77 s and 1.11 s, respectively (single diagnostic run, not
calibrated benchmarks).

The storage result uses one CRC-protected SMD1 dictionary model per channel and
SHR1 block payloads. Direct codec auditing measured 15,143,315 bytes including
the 80,366-byte model dictionary, versus 17,009,606 bytes for independently
self-contained four-second-maximum SHF1 groups. The importer trains on at most
the first 32,768 samples and 256 seconds per channel; unused or locally
unprofitable models
fall back and are not persisted.

The layout audit explains the remaining gap. With adaptive boundaries in
64-second independently self-contained groups, changing the maximum frame
span from one to four seconds reduces the codec payload from 18,459,739 bytes
(8.9298 bit/sample) to 17,009,606 bytes (8.2283 bit/sample). Encoding one
self-contained group per complete channel instead reduces the four-second
result to 15,153,307 bytes (7.3304 bit/sample); a 16-second maximum reaches
14,715,951 bytes (7.1188 bit/sample). This identifies
repeated per-window models as the next format-level target rather than a limit
of the S001 residual entropy.

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanProduction$' -v -count=1
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench '^BenchmarkSharedHuffmanProduction$/S001' -benchtime=200ms -count=3 -benchmem
```
