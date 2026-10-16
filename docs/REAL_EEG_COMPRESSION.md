# Original digital EEG compression measurements

Measured 2026-10-16, Linux amd64, AMD Ryzen 7 6800U, Go benchmark CPU suffix 16.
Source: five local recordings in `RealData/真实脑电`. Recordings are not included
in this repository. Each recording was read in full; annotation signals were
excluded. The original signed 16-bit EDF or 24-bit BDF integers were preserved,
including DC offsets. There was no physical calibration or quantization.

```bash
EEGDB_BENCH_EDF_DIR=/path/to/真实脑电 go test ./test/bench -run '^$' \
  -bench BenchmarkDigitalEDF -benchtime=1x -count=1 -benchmem
```

Every benchmark verifies full and one-second partial decoding for every channel
against the original samples before timing. Encoded sizes are exact and
deterministic. Times below are single measured runs, not statistical estimates.
The reference is the implementation before mixed Graph models, LPC cost-based
splitting, and compact Graph headers. Both versions use the same digital input.

## Graph Rice

| Recording | Channels / Hz / seconds | Before bytes | After bytes | Reduction | Encode seconds before → after |
|---|---|---:|---:|---:|---:|
| S001_merged | 64 / 160 / 1615 | 24,585,630 | 24,318,830 | 1.085% | 8.945 → 12.188 |
| close_eyes_ch8_1000hz_ND8_1 | 8 / 1000 / 135 | 1,028,268 | 1,002,375 | 2.518% | 0.330 → 0.542 |
| dance_ch8_1000hz_ND8_1 | 8 / 1000 / 252 | 1,917,835 | 1,866,046 | 2.700% | 0.637 → 1.030 |
| poetry_ch8_1000hz_ND8_2 | 8 / 1000 / 219 | 1,681,739 | 1,664,187 | 1.044% | 0.407 → 0.742 |
| unstoppable_ch8_1000hz_ND8_1 | 8 / 1000 / 215 | 1,772,657 | 1,723,780 | 2.757% | 0.525 → 0.875 |

The smaller streams cost more encoding time and allocation. The implementation
trains LPC only on the Rice-winning spatial residual and independent channel.
Trying LPC on every parent was substantially more expensive on S001 (36.7 s and
5.45 GB allocated per encode) for little additional size benefit.

## Standalone LPC-Rice

| Recording | Before bytes | After bytes | Reduction |
|---|---:|---:|---:|
| S001_merged | 24,683,000 | 24,682,996 | 0.00002% |
| close_eyes_ch8_1000hz_ND8_1 | 1,063,501 | 1,063,461 | 0.0038% |
| dance_ch8_1000hz_ND8_1 | 2,016,572 | 2,016,388 | 0.0091% |
| poetry_ch8_1000hz_ND8_2 | 1,833,352 | 1,832,991 | 0.0197% |
| unstoppable_ch8_1000hz_ND8_1 | 1,783,108 | 1,783,108 | 0% |

Cost-based splitting has negligible standalone benefit on these recordings.
Exhaustive split-tree fitting increased encoding time roughly 3–4× and was
discarded. The retained implementation screens residual Rice costs before
retraining children and accepts only a smaller complete payload. Final LPC
encoding times in this run increased approximately 2–7%.

Predictive Rice encoded sizes were unchanged on all five recordings. These
results are separate from the earlier DC-removed, 1 µV quantized int16 benchmark.
Compact Graph streams require a reader that supports GRRB version 3; the new
reader also accepts legacy versions 1 and 2 (see GRAPH_RICE_FORMAT.md).
