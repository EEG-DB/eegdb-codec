# Benchmarks

EEG codec benchmarks live in this package:

- `eeg_benchmark_test.go` — core adaptive/graph Rice benchmarks and shared fixtures
- `eeg_benchmark_all_test.go` — additional int16, multichannel, lossy, and float32 codecs

Run all benchmarks:

```bash
make bench
```

Or directly:

```bash
go test ./test/bench/... -run '^$' -bench BenchmarkEEGCodecs -benchmem
```

See [BENCHMARK.md](../../BENCHMARK.md) for methodology and interpretation.
