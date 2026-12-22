# Codec 基准 / Codec benchmarks

从仓库根目录运行。场景、计时边界和指标见 [基准指南](../../docs/BENCHMARK.md)。

Run from the repository root. See the [benchmark guide](../../docs/BENCHMARK.md) for the runner, workloads, timing boundaries and metrics.

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkCodec' -benchtime=1x -cpu=1
python3 scripts/benchmark.py --output /tmp/codec-benchmark --count 3
```

合成数据固定且可重复；使用 `--input FILE` 或 `--edf-dir DIR` 提供真实 EDF/BDF。输入和运行结果不提交到仓库。

Synthetic data is deterministic. Use `--input FILE` or `--edf-dir DIR` for real EDF/BDF input. Keep recordings and run outputs outside version control.

用 `go test ./test/bench -run '^$' -bench '^BenchmarkEstimateAccuracy$' -benchtime=1x -cpu=1` 单独检查整数信号的冷启动预估准确性。真实数据和指标定义见[基准指南](../../docs/BENCHMARK.md)。

Run `go test ./test/bench -run '^$' -bench '^BenchmarkEstimateAccuracy$' -benchtime=1x -cpu=1` to audit cold-start estimates. See the [benchmark guide](../../docs/BENCHMARK.md) for real recordings and metric definitions.

用 `BenchmarkScalarEstimate` 测单通道预估耗时，用 `BenchmarkBundleEstimate` 对照联合编码预估与实测大小。命令和指标见[基准指南](../../docs/BENCHMARK.md)。

Use `BenchmarkScalarEstimate` to time scalar planning and `BenchmarkBundleEstimate` to compare predicted and measured bundle sizes. See the [benchmark guide](../../docs/BENCHMARK.md) for commands and metrics.
