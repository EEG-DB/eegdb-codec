# eegdb-codec

EEGDB 的原生压缩与只读解压编解码库。

本仓库包含：

- Go 编解码实现：`pkg/codec`（门面）+ `internal/codec/*`（算法）
- 稳定线协议常量与事件类型：`pkg/wire`
- C ABI 只读解码库：`cmd/eegdb-codec`
- Python ctypes 封装与 wheel：`python/eegdb_codec`

Python 客户端只使用原生**读**编解码。数据库写入仍通过 TCP 向 EEGDB 上传 EDF/CDT。

架构与模块职责见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。  
`signal` / `format` / `block` / `segment` 四层详解见 [docs/LAYERS.md](docs/LAYERS.md)。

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
