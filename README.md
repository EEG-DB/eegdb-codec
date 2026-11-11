# eegdb-codec

EEGDB 的原生压缩与只读解压编解码库。

本仓库采用 [Apache License 2.0](LICENSE)（SPDX：`Apache-2.0`），允许商业和非商业使用、修改及再分发。许可证也包含贡献者专利授权。再分发时请保留许可证和适用的版权声明，并为修改过的文件保留变更说明。

`internal/codec/format/wavpack/` 包含遵循 BSD 3-Clause 的 WavPack 代码，其许可文本保存在该目录的 `license.txt`。Python wheel 会附带项目及该组件的许可证和 NOTICE 文件。

本仓库包含：

- Go 编解码门面：`pkg/codec`
- 具体算法实现：`internal/codec/*`
- 稳定线协议常量与事件类型：`pkg/wire`
- C ABI 只读解码库：`cmd/eegdb-codec`
- Python ctypes 封装 wheel：`python/eegdb_codec`

代码阅读入口：

- [代码调用链导读](docs/CODE_CALL_CHAIN.zh-CN.md)
- [架构说明](docs/ARCHITECTURE.md)
- [分层说明](docs/LAYERS.md)

Python 客户端只使用原生只读解码能力。数据库写入仍通过 TCP 上传到 EEGDB 主服务。

## Build

```bash
make test
make codec-shared
make codec-wheel
```

## EEG codec benchmark

See [BENCHMARK.md](BENCHMARK.md) for the complete benchmark methodology,
parameter reference, output-field definitions, and interpretation guidance.

The codec benchmark runs with a deterministic EEG-like fixture by default:

```bash
go test ./test/bench/... -run '^$' -bench BenchmarkEEGCodecs -benchmem
```

To benchmark a real recording, provide headerless interleaved little-endian
INT16 samples plus its channel count and sample rate:

```bash
EEGDB_BENCH_INT16=/data/recording.raw \
EEGDB_BENCH_CHANNELS=19 \
EEGDB_BENCH_RATE=256 \
go test ./test/bench/... -run '^$' -bench BenchmarkEEGCodecs -benchmem
```

`EEGQuality` reports RMSE, PRD, SNR, correlation, maximum absolute error, and
relative power error for the delta, theta, alpha, beta, and gamma bands.

Each codec benchmark reports encoding, full all-channel decoding, and a
one-second range read from the last channel. In addition to Go's `ns/op`,
`MB/s`, `B/op`, and `allocs/op`, the output includes compression `ratio`,
`bits/sample`, range `samples/read`, and lossless reconstruction `rmse` and
`max-error`.
