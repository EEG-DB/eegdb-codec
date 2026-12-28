# Codec benchmarks

[简体中文](README.md)

Run from the repository root. See the [benchmark guide](../../docs/en/benchmarks/README.md) for the runner, workloads, timing boundaries and metrics.

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkCodec' -benchtime=1x -cpu=1
python3 scripts/benchmark.py --output /tmp/codec-benchmark --count 3
```

Synthetic data is deterministic. Use `--input FILE` or `--edf-dir DIR` for real EDF/BDF input. Keep recordings and run outputs outside version control.

Run `go test ./test/bench -run '^$' -bench '^BenchmarkEstimateAccuracy$' -benchtime=1x -cpu=1` to audit cold-start estimates. See the [benchmark guide](../../docs/en/benchmarks/README.md) for real recordings and metric definitions.

Use `BenchmarkScalarEstimate` to time scalar planning and `BenchmarkBundleEstimate` to compare predicted and measured bundle sizes. See the [benchmark guide](../../docs/en/benchmarks/README.md) for commands and metrics.
