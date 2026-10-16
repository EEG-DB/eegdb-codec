# Benchmarks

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

See [BENCHMARK.md](../../BENCHMARK.md) for methodology and interpretation.
