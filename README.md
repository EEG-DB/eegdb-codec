# eegdb-codec

Native compression and read-decompression codecs for EEGDB.

This repository contains:

- Go codec implementations under `pkg/compress`
- stable EEGDB wire constants and event types under `pkg/common`
- a C ABI read codec in `cmd/eegdb-codec`
- a Python wrapper and wheel build under `python/eegdb_codec`

Python clients only use the native read codec. Database writes still happen by
uploading EDF/CDT data to EEGDB over TCP.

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
go test ./pkg/compress -run '^$' -bench BenchmarkEEGCodecs -benchmem
```

To benchmark a real recording, provide headerless interleaved little-endian
INT16 samples plus its channel count and sample rate:

```bash
EEGDB_BENCH_INT16=/data/recording.raw \
EEGDB_BENCH_CHANNELS=19 \
EEGDB_BENCH_RATE=256 \
go test ./pkg/compress -run '^$' -bench BenchmarkEEGCodecs -benchmem
```

`EEGQuality` reports RMSE, PRD, SNR, correlation, maximum absolute error, and
relative power error for the delta, theta, alpha, beta, and gamma bands.

Each codec benchmark reports encoding, full all-channel decoding, and a
one-second range read from the last channel. In addition to Go's `ns/op`,
`MB/s`, `B/op`, and `allocs/op`, the output includes compression `ratio`,
`bits/sample`, range `samples/read`, and lossless reconstruction `rmse` and
`max-error`.
