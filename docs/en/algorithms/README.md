# Codec architecture

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/algorithms/README.md)

Trace the public entry points and their responsibilities below.

```text
pkg/codec → internal/codec/strategy → signal, segment, multichannel, block, format
pkg/codec → internal/codec/registry → typed decoders
cmd/eegdb-codec → pkg/codec.DecodeRaw
```

[Algorithms](../formats/README.md) · [Calls](../internals/README.md)

The public API returns encoded bytes and an actual algorithm. Callers own sample grids, block boundaries and indexes. Wire definitions describe types, events and identifiers. Decoding uses persisted metadata and requires no selector state.

## Policy selection

Fast prioritizes encoding speed, Balanced trades time for size and Smallest searches for compact payloads. Type, length and signal statistics constrain candidates. `EstimateBalancedPCM` predicts a family and size for scalar planning. A stream can reuse an adaptive selector with stable channel keys. Compare bundles including directory and reference costs. Aggregate per-channel tile evidence on a common timeline and choose physical cuts in the calling storage layer.

<a id="ap16-archive"></a>

## INT16 archive

For INT16 blocks of at least 256 samples, Smallest can compare AP16 independent frames of up to 2048 samples under `AlgoAdaptivePCM`. Frame type 4 uses reversible two-level integer CDF 5/3 lifting and differences the coarse band. Type 5 uses four-tap normalized LMS on first differences with reconstructed Q14 updates. Predictors reset at frame boundaries.

## Lossy coding and reconstruction error

The explicit lossy APIs support DWT, DCT and floating-point voltage quantization. Check length, rate and units before comparing reconstructed samples. `EEGQuality` measures RMSE, PRD, SNR, correlation, maximum absolute error and band-power errors over the common length. Studio quality checks inspect the acquired signal itself and generate reviewable marks.

## Integer signals and residuals

Columnar mode 4 codes ranked levels with predictive Rice for up to 4096 values within a 65535 span. ERCE v3 parameter 63 signals sparse residual runs. Predictive rANS uses a static chunk model with 2048-sample restarts. GRRB v2 allows two references. Delta packing can factor out shared trailing zeros. Selected amd64 kernels use AVX2. Compare with `-tags purego` for scalar execution.
