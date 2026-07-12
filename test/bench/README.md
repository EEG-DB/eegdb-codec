# Benchmarks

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
