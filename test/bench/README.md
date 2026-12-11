# 压缩基准 / Compression benchmarks

本目录测量实际编码 API 的大小、吞吐量和区间解码性能。真实数据通过 `EEGDB_BENCH_EDF_DIR` 提供；不把个人记录或运行结果提交到仓库。未设置输入时，真实数据测试会跳过。

This directory measures size, throughput and range decoding through the codec APIs. Supply recordings through `EEGDB_BENCH_EDF_DIR`; keep personal recordings and run outputs outside the repository. Real-data tests skip when no input is configured.

```bash
# 合成数据 / Synthetic data
go test ./test/bench -run '^$' -bench . -benchmem

# 完整数字通道上的自适应编码 / Adaptive encoding of complete digital channels
EEGDB_BENCH_EDF_DIR=/path/to/recordings GOMAXPROCS=4 \
  go test ./test/bench -run '^TestRealAlgorithmBenchmark$' -count=1 -timeout=45m -v

# EDF/BDF 数字样本 / EDF/BDF digital samples
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench BenchmarkDigitalEDF -benchtime=1x -count=3 -benchmem

# 共享 Huffman 生产路径 / Shared Huffman production API
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanProduction$' -count=1 -v
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench '^BenchmarkSharedHuffmanProduction$' -count=3 -benchmem
```

数字样本测试保留原始有符号 16/24 位数据，不做校准、去直流或量化。注释不计入信号 payload。完整和区间回读与输入比较；文件读取和正确性检查不计入编码耗时。

Digital-sample tests preserve signed 16/24-bit input without calibration, DC removal or quantization. Annotations are excluded from signal payloads. Full and range reads are compared with the input; file reading and correctness checks are excluded from encoding timing.

比较时保持输入、参数、硬件和并发数一致，至少重复三次。记录原始字节、payload 字节、实际算法、编码/解码时间及代码版本。这里测量的是 codec，不是完整 EDB 文件或数据库服务吞吐量。

Keep inputs, parameters, hardware and concurrency identical when comparing runs, and repeat at least three times. Record raw bytes, payload bytes, selected algorithms, encode/decode times and code revision. These measurements describe the codec, not complete EDB files or database service throughput.

指标和多数据集运行方法见 [基准指南](../../docs/BENCHMARK.md)，格式见 [共享 Huffman](../../docs/SHARED_HUFFMAN.md)。

See the [benchmark guide](../../docs/BENCHMARK.md) for metrics and multi-dataset runs, and [Shared Huffman](../../docs/SHARED_HUFFMAN.md) for the format.
