# Reproducing codec benchmarks

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/benchmarks/README.md)

The suite measures lossless encoding, full/range decoding, adaptive stream selection and multi-channel encoding through `pkg/codec`. Results cover codec payloads only, excluding EDF headers, annotations, SSTable indexes, database metadata and network framing. Package-local microbenchmarks diagnose algorithm hotspots; `test/bench` is the comparison suite.

## Running

Requires Go, a CGO C compiler and Python 3.10+. The runner uses only Python's standard library. Run from the repository root:

```bash
# Smoke check, not a performance study
go test ./test/bench -run '^$' -bench '^BenchmarkCodec' -benchtime=1x -cpu=1

# Repeated synthetic measurements with reports
python3 scripts/benchmark.py --output /tmp/codec-run --count 5 --benchtime 500ms

# Complete real EDF/BDF recordings
python3 scripts/benchmark.py --input /data/recording.edf --output /tmp/codec-edf --count 5
python3 scripts/benchmark.py --edf-dir /data/recordings --output /tmp/codec-datasets --count 3

# Filter types, modes or operations
python3 scripts/benchmark.py --output /tmp/codec-meg \
  --filter '^BenchmarkCodec/meg-.*float64/(balanced|smallest)/decode' --count 5
```

The output directory must not exist. Missing input, parsing failure, unequal round trips, no matching measurements or subprocess failure produces a nonzero exit status. Set `EEGDB_BENCH_INPUT=/data/recording.edf` when running Go benchmarks directly.

## Workloads and timing boundaries

| Entry | Measurement |
| --- | --- |
| `BenchmarkCodec` | Full-channel encoding, full decoding and one-second range decoding. Integer inputs use LZ4, Zstd, FLAC, WavPack, fast, balanced, smallest and shared-huffman; floats use applicable lossless modes. |
| `BenchmarkCodecStream` | Integer channels encoded in one-second input chunks; each iteration starts a fresh selector and reuses state within that stream. |
| `BenchmarkCodecBundle` | Four correlated synthetic INT16 channels with Graph Rice, MC Rice and multi-channel FLAC; encode, decode all channels and read one second from one channel. |

Synthetic inputs use 512 Hz and 8,192 samples per channel: smooth EEG, noise, INT24 transients, Float32 EEG and Float64 MEG at T/T/m numerical scales. These are deterministic program fixtures, not clinical recordings. Real inputs retain signed digital 16/24-bit samples and each channel's own rate, excluding annotations, without calibration or quantization. Mixed rates need no alignment. Real-file runs skip the synthetic bundle suite.

Generation, file parsing, full round-trip comparisons and boundary-range checks are outside timing. Floats are compared bitwise. Timed decode calls include the public API's own parsing and validation; no hidden prepared-reader cache is installed. One-second ranges are capped at the available samples and follow a deterministic query sequence. Shared-Huffman size includes its model, directory and CRC; inputs exceeding its payload/frame limits explicitly skip that candidate while other algorithms remain measured.

## Metrics

| Metric | Definition |
| --- | --- |
| `ns/op`, `MB/s` | Time per operation and logical uncompressed-byte throughput; range reads count only returned samples. |
| `raw-B` | Logical bytes at 2/3/4/8 bytes per INT16/INT24/Float32/Float64 sample; INT24 does not use its Go int32 memory width. |
| `payload-B`, `payload/raw` | Actual payload bytes and payload divided by raw bytes; lower is smaller, and values may exceed 1. |
| `algo-id` | Selected scalar wire algorithm; a policy name does not identify the final algorithm. |
| `chunks/op`, `reused-chunks` | Chunks and reused decisions per complete streaming sequence. |
| `B/op`, `allocs/op` | Go allocations within timing; excludes native C allocations and process RSS. |

## Reports and comparisons

`metadata.json` records input SHA-256, commits and worktree state, Go/system/CPU information, modules, command and timing parameters. Raw logs and Go JSON events are retained per input. `results.csv`/`results.json` contain every measurement; `summary.csv` reports minimum, median and maximum per input and benchmark, without averaging compression ratios across recordings.

`--count` repeats measurements in the same Go test process; these are not independent-process trials or per-request P95/P99 measurements. Compare identical inputs, hardware, CPU counts, parameters and cache conditions, retaining each report. Use `GOWORK=off` for pinned dependencies; workspace runs also record local main-module revisions. Do not mix lossless and lossy results; this suite measures lossless paths only.

## Compression estimate accuracy

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkEstimateAccuracy$' -benchtime=1x -cpu=1
python3 scripts/estimate_accuracy.py --edf-dir ../open-data --output /tmp/codec-accuracy \
  --jobs 4 --validation 'S005|chb01|SC400'
```

The runner recursively reads EDF/BDF files. It samples full 1, 10 and 30 second windows at the start, middle and end of each integer channel, deduplicating equal starts per duration. Windows may overlap. Each window starts a fresh balanced selection with automatic Delta segmentation. Every candidate admitted by the production filters is encoded and verified sample by sample. The minimum covers only those candidates and excludes bundles, storage layout and history reuse. Delta sizes include any secondary wrapper.

The optional `--validation` regex labels relative paths without fitting any parameters. Split by subject to keep recordings together. A new output directory holds hashes, logs, per-window JSONL, `summary.csv` by dataset, folder, file, duration and split, and `families.csv` by candidate family. The standalone Go command uses synthetic data. Its elapsed time includes exhaustive trials and verification.

| Metric | Definition |
| --- | --- |
| WAPE / bias / P95 | Summary uses the smallest predicted candidate. Family rows use all admitted windows for that family. Divide summed absolute or signed errors by summed actual bytes. P95 uses per-window absolute relative errors. |
| Top-1 / Top-2 | Stable order by predicted size. Any actual minimum within the first one or two counts as a hit. |
| first_loss / selected_loss | Excess total bytes of the predicted first choice or the actual policy over the sum of candidate minima. |
| extra_attempts / no_gain | Attempts after the first and those that did not improve the running minimum, including raw fallback. |
| plan_time_pct | Instrumented elapsed share for profiling and plan construction relative to planning plus selection and encoding, excluding subsequent exhaustive checks. |

## Estimator cost and bundle accuracy

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkScalarEstimate$' -benchmem -cpu=1
EEGDB_BENCH_INPUT=/path/to/recording.edf go test ./test/bench -run '^$' -bench '^BenchmarkBundleEstimate$' -benchtime=15x -cpu=1
```

The scalar benchmark times balanced estimation on the full PCM input. The bundle benchmark groups digital channels by sample type, rate and sample count. It uses centered 1, 10 and 30 second windows that fit each group of at least two channels. Only joint estimation with existing scalar profiles is timed. Trial encoding and lossless verification of every decoded channel run outside the timer.

`mc-est-B` and `graph-est-B` report estimates before pruning. `mc-B` and `graph-B` give measured sizes. All four include bundle channel descriptors. `separate-B` sums independent payloads. Compute WAPE per algorithm by dividing the sum of absolute byte errors by the sum of measured bytes. A predicted saving alone does not determine the storage decision.

## Relating results to storage

Record input type, count, requested policy, selected algorithm and payload length. Measure block directories, model dictionaries, indexes and SQLite overhead using the storage database. Report transport and Studio analysis time separately.
