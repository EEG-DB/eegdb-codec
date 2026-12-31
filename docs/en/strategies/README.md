# Strategies

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/strategies/README.md)

Call `MeasureSignalTile` per numeric channel on a common timeline. Use one `WindowEvidence` per interval. Each `Add` returns a local change decision. `RecommendBoundary` combines channel votes and accumulated byte estimates. Integer cost uses a delta width estimate and floating-point cost uses raw width. Measure actual encoded payloads to compare compression sizes.

`codec.EstimateBalancedPCM` returns the family with the smallest predicted balanced cold-start payload and its byte estimate without encoding. Inputs are INT16 or signed INT24 stored in int32. The estimate excludes storage headers, bundles and calibration history. Speed preferences may change the final choice and Delta may use Zstd. Use this for screening candidates only. It is not a buffer size bound.

For admitted Delta candidates up to 16,384 samples, balanced refines segment widths and byte padding and checks wrapper eligibility before another trial. Predictive Rice accounts for partition headers and quotient rounding. For strongly smooth or alternating signals, LPC-Rice probes up to two runs of 512 samples each and estimates residual power using autocorrelation and Levinson–Durbin recursion. See the [benchmark guide](../benchmarks/README.md).

After ranked encoding saves about 25% or more over the scalar candidate twice in a row, the adaptive selector can skip up to seven consecutive scalar trials. It resumes comparison early if the profile changes materially or ranked size drifts by more than about 12.5%.

`NewPCMRangeIndex` indexes partitions in DeltaBitPack, LPC-Rice, Predictive Rice and Ranked Columnar streams. It borrows the compressed bytes. Keep them immutable and valid for the lifetime of the index. The caller owns the returned samples.
