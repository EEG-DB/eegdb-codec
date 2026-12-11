# Benchmarks

Compare codec versions using the real adaptive entry points on complete channels:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings GOMAXPROCS=4 GOWORK=off \
  go test ./test/bench -run '^TestRealAlgorithmBenchmark$' -count=1 -timeout=45m -v
```

This is the algorithm comparison: it passes each complete original digital
channel to `EncodeInt16SamplesWithCodec` or `EncodeInt32SamplesWithCodec`, using
the actual `Balanced` and `Smallest` selectors. All internal partitions and
codec candidates are chosen by the implementation. It does not pre-cut 1/16/30/60
second input windows, force an algorithm or use an exhaustive oracle. Source
sample rates are preserved, including mixed-rate files; annotations are excluded.
`EEGDB_BENCH_MAX_WINDOWS` does not truncate this benchmark.

Each `ALGORITHM_RESULT` JSON line includes raw bytes, codec payload bytes,
encode/decode time, and the actual selected algorithm, sample count and payload
checksum for every channel. Complete round-trip equality checks, parsing and
checksums are outside timing. These are codec measurements, not closed SSTable
sizes or database throughput. Run the identical harness against an explicit Git
baseline and the working tree on the same inputs, repeat at least three times,
and compare median times; storage-window experiments are separate controls.

Original EDF/BDF digital samples (no calibration, DC removal or quantization):

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench BenchmarkDigitalEDF -benchtime=1x -count=3 -benchmem
```

This benchmark excludes annotation signals, checks full and partial decoding
against the original signed 16/24-bit integers, and reports encoded bytes,
bits/sample and compression ratio relative to the source sample width. Rice and
LPC use their int32 APIs for both formats. Timing excludes file I/O and validation.
Keep recordings outside the repository. Mixed-rate signal sets are rejected.

Full-recording adaptive throughput, including mixed sample rates:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings GOWORK=off \
  go test ./test/bench -run '^$' -bench '^BenchmarkRealEDFThroughput$' \
  -benchtime=1x -count=3 -benchmem
```

This uses `Balanced` on one-second chunks, with separate aligned channel groups
for each sample rate. It reads all non-annotation digital INT16/INT24 signals
and validates every scalar and selected bundle before timing. File I/O and
validation are excluded from timing. It reports the raw signal bytes, selected
payload bytes, compression ratio and allocation counts without exhaustive
oracle search. Each iteration resets selector state and covers the full recording;
use the median of repeated runs when comparing versions. Storage framing and
filesystem write costs are not included.

Production-shaped adaptive oracle benchmark (one-second storage chunks):

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench BenchmarkRealEDFOracle -benchtime=1x -count=1 -benchmem
```

EDF signals use the INT16 codec path and BDF signals use INT24. For each chunk,
the setup phase exhaustively encodes the scalar codecs and the multi-channel
Rice, Graph Rice and eligible FLAC bundles. The oracle also includes cached
models produced by `fast`, `balanced` and `smallest` over the ordered chunk
sequence. Timed results report scalar/global regret, exact byte-size hit rate,
winner reuse, bundle cache/use rates, algorithm distribution, selected bytes
and oracle bytes. Every selected scalar and bundle payload is decoded and
checked before timing.

Selector diagnostics separate fresh exploration from cached execution:
`explore-%` is the share of scalar decisions that reran candidate selection;
`estimate-bias-%` and `estimate-mae-%` compare the calibrated winning estimate
with its encoded payload; `plan-oracle-hit-%` compares the planned signal codec
with the exact scalar oracle; and `explore-regret-%` / `cache-regret-%` attribute
payload loss to fresh decisions versus cached winners. The benchmark log also
prints the five most frequent planned/oracle algorithm mismatches.

For a quick representative run, cap each recording without changing its
one-second chunk size:

```bash
EEGDB_BENCH_MAX_WINDOWS=32 EEGDB_BENCH_EDF_DIR=/path/to/recordings \
  go test ./test/bench -run '^$' -bench BenchmarkRealEDFOracle -benchtime=1x
```

Compare empirical entropy with actual adaptive payloads:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFEntropy$' -v -count=1
```

This diagnostic computes zero-order plug-in Shannon entropy for original
samples, first differences and second differences, pooling each channel over
the entire recording before averaging channels. Actual payloads use one-second
chunks and include codec metadata and bundle descriptors, excluding storage
headers. These marginal entropy estimates are not entropy rates or guaranteed
codec lower bounds: finite-sample bias, nonstationarity, model transmission,
chunk resets and cross-channel context affect the comparison. A large gap
suggests experiments with residual distributions and entropy coders; it does
not establish an achievable percentage saving.

The experimental patched-delta diagnostic compares plain Delta, predictive
Rice, low-bit packing with a varint exception side stream, and frame bitpacking
over the same one-second chunks:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFPatchedDelta$' -v -count=1
```

It reports average per-block signed delta max/P90/P99 widths, empirical block
entropy, exception rate, common removable low bits, and actual payload bytes.
Patched payloads include a 13-byte header and exception positions/high bits;
every experimental payload is decoded and checked against its input. The
experimental format and exhaustive width search are test-only, with no
production codec ID or performance guarantee. Block plug-in entropy on short
windows can be strongly downward biased; do not treat it as achievable size.

Test explicit Huffman model transmission and reuse on unseen later data:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFHuffman$' -v -count=1
```

This experiment compares original samples and first differences, each with
per-block or shared per-channel trees. Shared trees train on the first 32
seconds (at most a quarter of the recording), then remain frozen for the
holdout. Unknown symbols use escape + 32-bit literals. Trees are serialized,
read back independently, and all payloads round-trip. Holdout sizes include
the entire transmitted tree once per channel, tree length fields, and 8-byte
block count/first-value headers. A second size includes the training prefix
stored raw. Production transform/model IDs and outer storage framing are not
specified. Baseline sizes use Smallest scalar selection on the same holdout,
with selector warm-up over the training prefix; bundles are not included.
Reported throughput is diagnostic wall-clock accumulation, not a calibrated
benchmark: shared training/tree setup is excluded, while local tree building
and serialization/parsing are included. Neither adaptive model updates nor
raw fallback is used, exposing distribution drift directly.

Exercise indexed shared models, updates, exact-size fallback, and independent
random reads in a standalone experimental container:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanArchive$' -v -count=1
```

`HXA1` stores model/data records, IDs, 12-byte index entries and 16-byte record
headers with CRC32 over record metadata and payload. Data records identify their
model, sample count, source width and fallback algorithm. An indexed block can
be read using its model without decoding earlier samples. This format is only
an experimental test fixture, not registered in production or the EEGDB wire
manifest. Channel/time-to-record mapping remains the caller's responsibility.

The first 32 seconds use the existing Smallest scalar path. Later 64-second
groups compare baseline payloads, the existing shared model, and a new model
trained exclusively on the preceding 32 seconds. Each block falls back when
Huffman is no smaller. A new model is published only if group savings exceed
both model transmission cost and savings from reusing the old model. Thus
decisions need up to 64 seconds of buffering, with no full-record lookahead.
Every group can fall back entirely; full archive size must not exceed the same
framed scalar baseline. All model/index/block overhead and the training prefix
are counted. This comparison does not include bundle selection.

The test decodes all blocks in a deterministic shuffled order, reconstructing
the referenced tree on every read. Separate tests reject payload/model CRC
errors, invalid model references and truncation. Diagnostic encode timing
includes baseline selection, training and both Huffman candidates, but excludes
the final archive serialization and file I/O. Decode timing includes model
loading, decoding and comparison with original samples; it is not a calibrated
throughput benchmark.

Compare joint Huffman/scalar/bundle selection with an identical bundle baseline:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanJoint$' -v -count=1
```

Both sides exhaustively measure MultiChannelRice, GraphRice and eligible FLAC
bundles alongside the same Smallest scalar results. Bundle records contain
channel descriptors and can be read independently by channel. The experiment
compares mixed Huffman/fallback scalars with the best measured baseline per
window, then commits a 64-second group only when its savings pay for every
referenced new model. Existing tables may be reused without retransmission;
unused candidate tables are discarded. All original samples, including the
initial 32 seconds, and all record/index/descriptor/model costs are counted.
Every output channel/window is read in shuffled order and compared exactly.
The per-record index is included, but application-level channel/time mapping
and the production EEGDB storage format are outside this experimental fixture.
This is a size experiment with exhaustive candidate execution: its diagnostic
throughput must not be compared directly with production selector benchmarks.

To test a faster selection policy, set `EEGDB_HUFFMAN_JOINT_FAST=1` for the
same command. This replaces exhaustive bundle encoding with the existing
adaptive bundle selector and reuses its scalar profiles. Before training it
samples at most 2048 past differences and requires empirical entropy plus
0.75 bit/sample to beat the previous group's measured scalar size. This is
a heuristic gate, not an entropy bound. Active models are audited for possible
replacement every 256 seconds instead of every 64 seconds. Actual payload
comparison and group model-cost checks still determine whether to commit.

The fast policy has its own adaptive-bundle baseline, so compare **absolute
archive bytes** with the exhaustive policy rather than their saving percentages.
Less bundle search can increase output size on some recordings. Both policies
report time spent in training, scalar encoding, Huffman and bundle encoding.
Random reads are additionally repeated with a bounded 128-model FIFO cache;
model/data CRCs are still checked even on hits. Cache setup starts empty and
tree misses are included in the reported cached-read time. The cache is by
model count, not a byte-memory budget. These remain experimental policies and
diagnostic timings, not changes to production compression defaults.

For measured-benefit bundle auditing, set `EEGDB_HUFFMAN_BUNDLE_AUDIT=1`
(this also enables the fast Huffman training policy). A full audit measures all
eligible bundle candidates; subsequent windows encode only the cached winner
and compare its exact size with scalar output. Audit intervals are 8, 16 or
64 windows according to the measured winner/runner-up margin. A change of more
than 5% in the scalar budget, a changed sample shape, or an observed bundle
ratio shift greater than 0.03 triggers an earlier audit. Negative choices are
audited after eight windows. A cached candidate already encoded in the current
window is reused during the audit rather than encoded twice.

If existing, already-transmitted Huffman models produce a mixed payload at
least 5% below the last observed bundle/scalar ratio, bundle encoding can be
skipped. At most eight consecutive windows may skip before a mandatory audit.
This prediction is heuristic; it cannot guarantee equivalence to exhaustive
search. Skipped windows use scalar output as the fallback baseline for group
accounting, so the logged baseline depends on the selected policy. Compare
absolute archive sizes across policies. Updated numbers and caveats are in
[SHARED_HUFFMAN_RESULTS.md](../../docs/archive/SHARED_HUFFMAN_RESULTS.md).

Formal SHF1 regression and Go benchmarks use the production API and are separate
from the experimental archives above:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanProduction$' -v -count=1
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench '^BenchmarkSharedHuffmanProduction$/S001' -benchtime=200ms -count=3 -benchmem
```

See [the formal format/API](../../docs/SHARED_HUFFMAN.md) for rollout constraints.

EEG codec benchmarks live in this package:

- `eeg_benchmark_test.go` — core adaptive/graph Rice benchmarks and shared fixtures
- `eeg_benchmark_all_test.go` — additional int16, multichannel, lossy, and float32 codecs
- `datasets.example.tsv` — multi-dataset manifest template (copy to `datasets.tsv`)

Run all benchmarks (synthetic fixture by default):

```bash
make bench
```

Or directly:

```bash
go test ./test/bench/... -run '^$' -bench BenchmarkEEGCodecs -benchmem
```

Multi-dataset release table (real clips + synthetic):

```bash
cp test/bench/datasets.example.tsv test/bench/datasets.tsv
# fill local INT16 raw paths, then:
BENCH_MANIFEST=test/bench/datasets.tsv make bench-datasets
```

See [BENCHMARK.md](../../docs/BENCHMARK.md) for methodology and interpretation.
