# 压缩实验记录

本页保存历史实验的输入范围、方法、结果和复现命令。当前公共接口说明见 [架构](ARCHITECTURE.md)、[共享 Huffman 格式](SHARED_HUFFMAN.md) 和 [基准指南](BENCHMARK.md)。

## Shared Huffman selection experiments

Recordings: local recordings, original digital samples, one-second
chunks. These are test-only HXA1 archives, not production EEGDB files.

Both policies include the training prefix, serialized models, CRC record
headers, record indexes and bundle descriptors. Channel/time-to-record mapping
remains external. The exhaustive baseline measures all eligible bundles; the
fast policy uses the existing adaptive bundle selector. Each policy guarantees
no archive growth relative to its own identically framed baseline, not to the
other policy's baseline.

| Recording | Exhaustive joint bytes | Fast joint bytes | Fast size change |
|---|---:|---:|---:|
| S001 | 19,000,260 | 19,060,743 | +0.32% |
| close_eyes | 1,041,422 | 1,075,299 | +3.26% |
| dance | 1,945,801 | 1,994,775 | +2.52% |
| poetry | 1,706,255 | 1,718,478 | +0.72% |
| unstoppable | 1,794,196 | 1,874,242 | +4.46% |

S001's exhaustive baseline without Huffman was 27,166,307 bytes. The fast joint
archive is 29.84% smaller than that baseline. The fast policy's own weaker
baseline was 30,055,381 bytes; its 36.58% saving must not be confused with the
29.84% comparison against exhaustive bundles.

Diagnostic throughput on Ryzen 7 6800U:

- Exhaustive S001 encode: 4.27 MB/s. Stage times: bundle 4.96 s, Huffman 1.84 s,
  scalar 0.62 s, training 0.24 s.
- Fast S001 encode over three repetitions: 10.40, 10.79, 10.99 MB/s. All three
  archives were exactly 19,060,743 bytes.
- Fast S001 cold random decode: 18.70–18.95 MB/s. With an initially empty
  128-model FIFO cache: 47.43–47.47 MB/s; 64 misses and 101,065 hits.
- Fast model training: 448 attempts, 1,152 skipped; 64 transmitted tables.
  All four INT24 recordings skipped Huffman training and retained ordinary
  scalar/bundle representations.

Timing includes candidate work and archive serialization; input file I/O is
excluded. Decode includes random scheduling, CRC checks, decoding and equality
checks. These are accumulated test timings, not Go benchmark measurements or
directly comparable to production throughput.

Reproduce with:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanJoint$' -v -count=1

EEGDB_HUFFMAN_JOINT_FAST=1 EEGDB_BENCH_EDF_DIR=/path/to/recordings \
  go test ./test/bench -run '^TestRealEDFSharedHuffmanJoint$' -v -count=1

EEGDB_HUFFMAN_JOINT_FAST=1 EEGDB_BENCH_EDF_DIR=/path/to/recordings \
  go test ./test/bench -run '^TestRealEDFSharedHuffmanJoint$/S001' -v -count=3
```

Every channel/window passed exact reconstruction in shuffled order, both with
and without the model cache. Focused tests cover cache capacity/eviction,
disabled caching, corruption even on cache hits, invalid model references,
truncation and bundle channel bounds. Production format registration and
application storage integration remain pending.

### Measured-benefit bundle audit

Set `EEGDB_HUFFMAN_BUNDLE_AUDIT=1` for `TestRealEDFSharedHuffmanJoint`.
This enables fast Huffman training, periodic measured bundle selection, early
audits on benefit drift, and guarded skips when reused Huffman models already
beat the expected bundle size. All output channels/windows passed random
reconstruction with and without the model cache.

| Recording | Audited joint bytes | Change vs exhaustive joint | Encode MB/s |
|---|---:|---:|---:|
| S001 | 19,006,981 | +0.035% | 12.40 |
| close_eyes | 1,044,784 | +0.323% | 10.41 |
| dance | 1,946,050 | +0.013% | 9.63 |
| poetry | 1,706,255 | 0% | 10.52 |
| unstoppable | 1,795,714 | +0.085% | 10.11 |

S001 used 64 models and skipped bundle encoding in 1,332 windows. It performed
185 full bundle audits and 468 bundle encode attempts, compared with 3,230
attempts for exhaustive encoding of two bundles per window. Its bundle stage
fell from about 4.96 s to 0.82 s. Cached random decode measured 41.06 MB/s;
remaining bundle windows are more expensive to read than scalar/Huffman ones.
Three additional S001 runs produced exactly 19,006,981 bytes each. Encoding
measured 12.02, 12.68 and 12.30 MB/s; cached random decoding measured 40.69,
40.71 and 38.84 MB/s. Audit/skip/encode counts were identical on all runs.

These sizes are measured results, not guaranteed bounds against exhaustive
search on unseen recordings. The policy's own fallback baseline also changes
when bundle encoding is skipped; do not compare saving percentages between
policies. All results remain experimental and do not change production
defaults.

### Formal SHF1 implementation

The formal API uses self-contained per-channel grouped payloads, not HXA1.
`TestRealEDFSharedHuffmanProduction` compares 64-second groups with identical
ordinary Smallest grouped baselines, including all model/directory/CRC costs.

| Recording | Ordinary grouped bytes | SHF1-selected bytes |
|---|---:|---:|
| S001 | 24,708,617 | 18,459,739 |
| close_eyes | 1,063,725 | 1,063,725 |
| dance | 2,015,954 | 2,015,954 |
| poetry | 1,841,263 | 1,841,263 |
| unstoppable | 1,783,668 | 1,783,668 |

S001 saves 25.29% and uses SHF1 in 1,659 groups (5 fallbacks). Every sample
round-trips and cached ranges crossing frame boundaries match original values.

Go benchmark, first S001 channel's first 64 seconds, 200ms × 3: encode including
baseline comparison 8.09–8.81 MB/s, payload 11,471 bytes; cold 160-sample range
26.1–27.2 µs; prepared reader 4.61–4.73 µs (67.6–69.4 MB/s, int32 output
represented using the original INT16 byte width). These are not full-record
or multi-channel throughput numbers.

Storage end-to-end test `TestRealEDFSharedHuffmanImport` imports the entire S001
file twice with identical automatic 60-second windows and Smallest bundle
selection, using four-second SHF1 frames. Ordinary SSTable: 24,846,542 bytes;
opted-in shared-model storage: 15,218,641 bytes, a 38.75% reduction. Both have 27 blocks and 64
channels. All samples of all channels were compared exactly. Observed import
times were about 0.77 s and 1.11 s, respectively (single diagnostic run, not
calibrated benchmarks).

The storage result uses one CRC-protected SMD1 dictionary model per channel and
SHR1 block payloads. Direct codec auditing measured 15,143,315 bytes including
the 80,366-byte model dictionary, versus 17,009,606 bytes for independently
self-contained four-second-maximum SHF1 groups. The importer trains on at most
the first 32,768 samples and 256 seconds per channel; unused or locally
unprofitable models
fall back and are not persisted.

The layout audit explains the remaining gap. With adaptive boundaries in
64-second independently self-contained groups, changing the maximum frame
span from one to four seconds reduces the codec payload from 18,459,739 bytes
(8.9298 bit/sample) to 17,009,606 bytes (8.2283 bit/sample). Encoding one
self-contained group per complete channel instead reduces the four-second
result to 15,153,307 bytes (7.3304 bit/sample); a 16-second maximum reaches
14,715,951 bytes (7.1188 bit/sample). This identifies
repeated per-window models as the next format-level target rather than a limit
of the S001 residual entropy.

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanProduction$' -v -count=1
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench '^BenchmarkSharedHuffmanProduction$/S001' -benchtime=200ms -count=3 -benchmem
```

## 跨编码器切段规划实验（2026-11-25）

`pkg/codec.PlanJointInt16` 和 `PlanJointInt24` 是显式调用的实验 API。它们返回一组独立可解码的区间载荷及算法号；当前没有对应的单载荷 wire 容器，storage 的默认写入不调用它们。

### 规划流程

1. 先用现有 `smallest` 策略编码整个输入窗口，保留可直接回退的真实基线。
2. 每 256 样本探测一阶、二阶差分位宽的局部变化，最多保留 6 个候选边界。每段至少 512 样本且约 1 秒。
3. 对候选区间调用现有 `SignalProfile` 和 PCM 码长估算，比较 raw、Delta BitPack、Predictive Rice、LPC-Rice、Adaptive PCM（INT24 另含 Frame BitPack）。LPC-Rice 仍负责区间内的动态 partition。
4. 在最多 3 段的小图上做动态规划。每条边的估计代价是 `估计 payload + 24 字节段头 + 编码器成本权重`。
5. 仅实际编码估计最优的多段方案。若实际总字节数没有比整窗基线至少少 64 字节，则返回基线。

边界探测、估算次数、段数和最终试编码数均有上限。这避免了前一轮“每个候选边界都完整试编码”的开销，但不能保证找到全局最小方案。`CPUWeightBytes` 是排序权重，不是实测耗时模型。

### 完整 EDF 对照

使用 5 个本地完整 EDF，读取原始数字样本。两组均逐通道、按原有 10/30/60 秒物理窗口编码；对照基线是 `BlockCodecSmallest`，未启用跨通道 bundle。表中计入每段 24 字节头部，**不代表完整 EDB 文件大小**。

```bash
cd eegdb-storage
EEGDB_BENCH_EDF_DIR=/path/to/recordings \
GOMAXPROCS=4 go test ./internal/sstable \
  -run '^TestJointSegmentBenchmark$' -count=1 -timeout=20m -v
```

| EDF | 基线字节 | 规划字节 | 节省 | 接受切点 | 编码时间倍数 |
|---|---:|---:|---:|---:|---:|
| S001_merged | 24,761,966 | 24,761,966 | 0 | 0 | 1.91× |
| close_eyes_ch8_1000hz_ND8_1 | 1,065,108 | 1,065,108 | 0 | 0 | 1.86× |
| dance_ch8_1000hz_ND8_1 | 2,018,518 | 2,018,443 | 75 | 2 | 1.82× |
| poetry_ch8_1000hz_ND8_2 | 1,836,923 | 1,836,834 | 89 | 1 | 1.99× |
| unstoppable_ch8_1000hz_ND8_1 | 1,786,435 | 1,786,435 | 0 | 0 | 2.02× |
| **合计** | **31,468,950** | **31,468,786** | **164（0.00052%）** | **3** | **1.91×** |

其中一个接受的切点发生了编码器切换。所有区间均逐样本无损回读通过。联合规划在这批 EDF 上可以工作，但收益远小于规划开销；不应作为默认 storage 写入方案。此前直接把同一通道多个 chunk 放进一个 EDB block 的尝试会出现回读缺失，因此本实验没有把多段计划落成 EDB。

当前原型只覆盖原始 INT16/INT24。EDF 量程派生的 FLOAT32/FLOAT64 在上一轮实验里几乎全部胜出于精确整数化路径，Gorilla 切段收益很小；本规划器未加入浮点估算。若继续优化，应优先减少全窗基线与规划阶段的重复画像，并在真正无法精确整数化的原生浮点 EEG 上验证。
