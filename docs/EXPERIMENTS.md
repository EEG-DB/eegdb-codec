<a id="压缩实验记录"></a>

# 压缩实验记录 / Compression of experimental records

本页保存历史实验的输入范围、方法、结果和复现命令。当前公共接口说明见 [架构](ARCHITECTURE.md)、[共享 Huffman 格式](SHARED_HUFFMAN.md) 和 [基准指南](BENCHMARK.md)。

This page saves the input range, method, result and recurrence command of historical experiments. For a description of the current public interface, see [架构](ARCHITECTURE.md), [共享 Huffman 格式](SHARED_HUFFMAN.md) and [基准指南](BENCHMARK.md).

<a id="shared-huffman-selection-experiments"></a>

## 共享的Huffman选择实验 / Shared Huffman selection experiments

记录: 本地录音、 原始数字样本、 一秒块。 这些是只测试的 HXA1 档案, 而不是生产 EEGDB 文件 。

Recordings: local recordings, original digital samples, one-second chunks. These are test-only HXA1 archives, not production EEGDB files.

两种政策都包括培训前缀、序列模型、CRC记录头、记录索引和捆绑描述符。通道/时间到记录映射仍然是外部的。详尽的基线测量所有符合条件的捆绑;快速政策使用现有的适应捆绑选择器。 每项政策都保证,相对于其自身相同的基准,而不是其他政策的基线,档案不会增长。

Both policies include the training prefix, serialized models, CRC record headers, record indexes and bundle descriptors. Channel/time-to-record mapping remains external. The exhaustive baseline measures all eligible bundles; the fast policy uses the existing adaptive bundle selector. Each policy guarantees no archive growth relative to its own identically framed baseline, not to the other policy's baseline.

| Recording | 耗尽联合字节<br>Exhaustive joint bytes | 快速连接字节<br>Fast joint bytes | 快速大小变化<br>Fast size change |
|---|---:|---:|---:|
| S001 | 19,000,260 | 19,060,743 | +0.32% |
| close_eyes | 1,041,422 | 1,075,299 | +3.26% |
| dance | 1,945,801 | 1,994,775 | +2.52% |
| poetry | 1,706,255 | 1,718,478 | +0.72% |
| unstoppable | 1,794,196 | 1,874,242 | +4.46% |

S001没有Huffman的详尽基准是27,166,307字节。 快速联合档案比基线小29.84%。 快速政策本身较弱的基准是30,055,381字节;其36.58%的节省不得与29.84%的对比与详尽的捆绑相混淆。

S001's exhaustive baseline without Huffman was 27,166,307 bytes. The fast joint archive is 29.84% smaller than that baseline. The fast policy's own weaker baseline was 30,055,381 bytes; its 36.58% saving must not be confused with the 29.84% comparison against exhaustive bundles.

Ryzen 7,6800U的诊断吞吐量:

Diagnostic throughput on Ryzen 7 6800U:

- Expertive S001 编码: 4.27 MB/s. 阶段时间:捆绑 4.96 s, Huffman 1.84 s, scalar 0.62 s, 训练 0.24 s.<br>Exhaustive S001 encode: 4.27 MB/s. Stage times: bundle 4.96 s, Huffman 1.84 s, scalar 0.62 s, training 0.24 s.
- Fast S001在三次重复中编码:10.40,10.79,10.99 MB/s. 这三个档案的准确数字是19.060,743字节.<br>Fast S001 encode over three repetitions: 10.40, 10.79, 10.99 MB/s. All three archives were exactly 19,060,743 bytes.
- Fast S001 Cold 随机解码: 18.70–18.95 MB/s. 最初是空的128型FIFO缓存: 47.43–47.47 MB/s; 64 missing and 101,065 命中.<br>Fast S001 cold random decode: 18.70–18.95 MB/s. With an initially empty 128-model FIFO cache: 47.43–47.47 MB/s; 64 misses and 101,065 hits.
- 快速模型培训:448次尝试,1 152次跳过;64次传输表格。所有4次INT24录音都跳出Huffman培训并保留了普通的scalar/bundle演示。<br>Fast model training: 448 attempts, 1,152 skipped; 64 transmitted tables. All four INT24 recordings skipped Huffman training and retained ordinary scalar/bundle representations.

定时包括候选工作和存档序列化;输入文件一/O被排除在外. 解码包括随机调度,CRC检查,解码和等值检查等,这些都是累积的测试时间,不是Go基准测量或直接可与生产吞吐量相比.

Timing includes candidate work and archive serialization; input file I/O is excluded. Decode includes random scheduling, CRC checks, decoding and equality checks. These are accumulated test timings, not Go benchmark measurements or directly comparable to production throughput.

Reproduce with:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanJoint$' -v -count=1

EEGDB_HUFFMAN_JOINT_FAST=1 EEGDB_BENCH_EDF_DIR=/path/to/recordings \
  go test ./test/bench -run '^TestRealEDFSharedHuffmanJoint$' -v -count=1

EEGDB_HUFFMAN_JOINT_FAST=1 EEGDB_BENCH_EDF_DIR=/path/to/recordings \
  go test ./test/bench -run '^TestRealEDFSharedHuffmanJoint$/S001' -v -count=3
```

每个频道/窗口都按洗牌顺序通过精确重建,无论是否有模型缓存。焦点测试覆盖了缓存容量/缓存、禁用缓存、腐败甚至缓存点击、无效的模型引用、截取和捆绑频道边框。生产格式注册和应用程序存储集成仍有待完成。

Every channel/window passed exact reconstruction in shuffled order, both with and without the model cache. Focused tests cover cache capacity/eviction, disabled caching, corruption even on cache hits, invalid model references, truncation and bundle channel bounds. Production format registration and application storage integration remain pending.

<a id="measured-benefit-bundle-audit"></a>

### 计量效益捆绑审计 / Measured-benefit bundle audit

为 `TestRealEDFSharedHuffmanJoint` 设定 `EEGDB_HUFFMAN_BUNDLE_AUDIT=1` 。 这允许快速的 Huffman 培训、 定期测量的捆绑选择、 对收益漂移的早期审计, 以及当重新使用 Huffman 模型时小心跳过预期的捆绑大小 。 所有输出通道/ 窗口都通过随机重建, 而不需要模型缓存 。

Set `EEGDB_HUFFMAN_BUNDLE_AUDIT=1` for `TestRealEDFSharedHuffmanJoint`. This enables fast Huffman training, periodic measured bundle selection, early audits on benefit drift, and guarded skips when reused Huffman models already beat the expected bundle size. All output channels/windows passed random reconstruction with and without the model cache.

| Recording | 已审计的联合字节<br>Audited joint bytes | 更改与详尽无遗的联合<br>Change vs exhaustive joint | Encode MB/s |
|---|---:|---:|---:|
| S001 | 19,006,981 | +0.035% | 12.40 |
| close_eyes | 1,044,784 | +0.323% | 10.41 |
| dance | 1,946,050 | +0.013% | 9.63 |
| poetry | 1,706,255 | 0% | 10.52 |
| unstoppable | 1,795,714 | +0.085% | 10.11 |

S001在1 332个窗口中使用了64个模型并跳出捆绑编码,它进行了185个全捆绑审计和468个捆绑编码尝试,3 230个试图将每个窗口的两个捆绑编码详尽无遗。它的捆绑阶段从4.96 s下降到了0.82 s。Cached随机解码测量了41.06 MB/s;剩余的捆绑窗口比scalar/Huffman的要贵;另外3个S001运行生产了整整19 006 981个字节,分别是12.02、12.68和12.30 MB/s;缓存随机解码测量了40.69、40.71和38.84 MB/s。在所有运行中,审计/skip/encode计数完全相同。

S001 used 64 models and skipped bundle encoding in 1,332 windows. It performed 185 full bundle audits and 468 bundle encode attempts, compared with 3,230 attempts for exhaustive encoding of two bundles per window. Its bundle stage fell from about 4.96 s to 0.82 s. Cached random decode measured 41.06 MB/s; remaining bundle windows are more expensive to read than scalar/Huffman ones. Three additional S001 runs produced exactly 19,006,981 bytes each. Encoding measured 12.02, 12.68 and 12.30 MB/s; cached random decoding measured 40.69, 40.71 and 38.84 MB/s. Audit/skip/encode counts were identical on all runs.

这些大小是测量的结果,不能保证在无所不见的录音上进行详尽的搜索。当捆绑编码被跳过时,保险单本身的倒置基线也会发生变化;不比较保险单之间的储蓄百分比。所有结果仍然是实验性的,不会改变生产默认值。

These sizes are measured results, not guaranteed bounds against exhaustive search on unseen recordings. The policy's own fallback baseline also changes when bundle encoding is skipped; do not compare saving percentages between policies. All results remain experimental and do not change production defaults.

<a id="formal-shf1-implementation"></a>

### 正式实施SHF1 / Formal SHF1 implementation

正式的API使用自成一体的每道分组有效载荷,而不是HXA1. `TestRealEDFSharedHuffmanProduction`将64秒分组与相同的普通最小分组基准进行比较,包括所有模型/指令/CRC费用。

The formal API uses self-contained per-channel grouped payloads, not HXA1. `TestRealEDFSharedHuffmanProduction` compares 64-second groups with identical ordinary Smallest grouped baselines, including all model/directory/CRC costs.

| Recording | 普通组字节<br>Ordinary grouped bytes | SHF1 选定字节<br>SHF1-selected bytes |
|---|---:|---:|
| S001 | 24,708,617 | 18,459,739 |
| close_eyes | 1,063,725 | 1,063,725 |
| dance | 2,015,954 | 2,015,954 |
| poetry | 1,841,263 | 1,841,263 |
| unstoppable | 1,783,668 | 1,783,668 |

S001节省了25.29%,在1,659个组(5个倒计时)中使用了SHF1. 每个样本的回转和缓存范围跨帧边界都与原始值相匹配.

S001 saves 25.29% and uses SHF1 in 1,659 groups (5 fallbacks). Every sample round-trips and cached ranges crossing frame boundaries match original values.

Go基准,首个S001频道的前64秒200ms×3:编码包括基线比较8.09–8.81 MB/s,有效载荷11,471字节;冷160-样本范围26.1–27.2μs;已准备好的读取器4.61–4.73μs(67.6–69.4 MB/s,以原始INT16字节宽表示的倒数32输出),这些不是全记录或多通道通量数字.

Go benchmark, first S001 channel's first 64 seconds, 200ms × 3: encode including baseline comparison 8.09–8.81 MB/s, payload 11,471 bytes; cold 160-sample range 26.1–27.2 µs; prepared reader 4.61–4.73 µs (67.6–69.4 MB/s, int32 output represented using the original INT16 byte width). These are not full-record or multi-channel throughput numbers.

存储端到端测试 `TestRealEDFSharedHuffmanImport` 两次以相同的自动60秒窗口和最小的捆绑选择导入了整个S001文件,使用四秒SHF1帧. 普通SSTable: 24,846,542字节; 选择共享模式存储 : 15,218,641字节,减少38.75%。 两者都有27个块和64个通道。 所有通道的样本都进行了精确的比较。 观察的导入时间分别为0.77秒和1.11秒(单次诊断运行,没有校准基准) 。

Storage end-to-end test `TestRealEDFSharedHuffmanImport` imports the entire S001 file twice with identical automatic 60-second windows and Smallest bundle selection, using four-second SHF1 frames. Ordinary SSTable: 24,846,542 bytes; opted-in shared-model storage: 15,218,641 bytes, a 38.75% reduction. Both have 27 blocks and 64 channels. All samples of all channels were compared exactly. Observed import times were about 0.77 s and 1.11 s, respectively (single diagnostic run, not calibrated benchmarks).

存储结果使用每个信道一个受CRC保护的SRMD1字典模型和SHR1块有效载荷. 直接编码审核测量了15,143,315个字节,包括80,366字节模型词典,相对于独立自成一体的四秒最大SHF1组的17,009,606个字节. 进口列车最多在前32,768个样本上行走,每道256秒;未使用或本地无盈利的模型倒行走而不再被坚持.

The storage result uses one CRC-protected SMD1 dictionary model per channel and SHR1 block payloads. Direct codec auditing measured 15,143,315 bytes including the 80,366-byte model dictionary, versus 17,009,606 bytes for independently self-contained four-second-maximum SHF1 groups. The importer trains on at most the first 32,768 samples and 256 seconds per channel; unused or locally unprofitable models fall back and are not persisted.

排版审计解释了剩余差距. 适应性边界在64秒独立自成群中,最大框架跨由一秒改为四秒将编码有效载荷从18,459,739字节(8.92998比特/样板)减少到17,009,606字节(8.2283比特/样板),将每个完整通道的一个自成群编码为15,153,307字节(7.3304比特/样板);16秒最大可达14,715,951字节(7.1188比特/样板),这确定了重复的倒窗模型是下一级格式目标,而不是S001剩余嵌入的极限.

The layout audit explains the remaining gap. With adaptive boundaries in 64-second independently self-contained groups, changing the maximum frame span from one to four seconds reduces the codec payload from 18,459,739 bytes (8.9298 bit/sample) to 17,009,606 bytes (8.2283 bit/sample). Encoding one self-contained group per complete channel instead reduces the four-second result to 15,153,307 bytes (7.3304 bit/sample); a 16-second maximum reaches 14,715,951 bytes (7.1188 bit/sample). This identifies repeated per-window models as the next format-level target rather than a limit of the S001 residual entropy.

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanProduction$' -v -count=1
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench '^BenchmarkSharedHuffmanProduction$/S001' -benchtime=200ms -count=3 -benchmem
```

<a id="跨编码器切段规划实验2026-11-25"></a>

## 跨编码器切段规划实验（2026-11-25） / Cross-codifier cut-off planning experiment (2026-11-25)

`pkg/codec.PlanJointInt16` 和 `PlanJointInt24` 是显式调用的实验 API。它们返回一组独立可解码的区间载荷及算法号；当前没有对应的单载荷 wire 容器，storage 的默认写入不调用它们。

`pkg/codec.PlanJointInt16` and `PlanJointInt24` are visible calls of experiments API. They return a set of independently decodeable inter-area loads and algorithm numbers; there is currently no corresponding single-load wire containers, and the default writing for storage does not call them.

<a id="规划流程"></a>

### 规划流程 / Planning process

1. 先用现有 `smallest` 策略编码整个输入窗口，保留可直接回退的真实基线。<br>Encoding the entire input window using the existing `smallest` policy to maintain a real baseline from which you can retreat directly.
2. 每 256 样本探测一阶、二阶差分位宽的局部变化，最多保留 6 个候选边界。每段至少 512 样本且约 1 秒。<br>A maximum of 6 candidate boundaries are retained for each 256 sample to detect local variations in the width of the first and second steps. Each segment is at least 512 samples and about 1 second.
3. 对候选区间调用现有 `SignalProfile` 和 PCM 码长估算，比较 raw、Delta BitPack、Predictive Rice、LPC-Rice、Adaptive PCM（INT24 另含 Frame BitPack）。LPC-Rice 仍负责区间内的动态 partition。<br>Compare existing `SignalProfile` and PCM code long estimates for candidate ranges with raw, Delta BitPack, Predictive Rice, LPC-Rice, Adaptive PCM (INT24 also includes Frame BitPack). The LPC-Rice is still responsible for the dynamics of the compartment.
4. 在最多 3 段的小图上做动态规划。每条边的估计代价是 `估计 payload + 24 字节段头 + 编码器成本权重`。<br>The estimated cost for each side is `估计 payload + 24 字节段头 + 编码器成本权重`.
5. 仅实际编码估计最优的多段方案。若实际总字节数没有比整窗基线至少少 64 字节，则返回基线。<br>Only the actual coding estimates the optimal multi-part scheme. If the actual total byte is not at least 64 bytes less than the window-wide baseline, then the baseline returns.

边界探测、估算次数、段数和最终试编码数均有上限。这避免了前一轮“每个候选边界都完整试编码”的开销，但不能保证找到全局最小方案。`CPUWeightBytes` 是排序权重，不是实测耗时模型。

Border detection, estimation, number of segments and final test coding are capped. This avoids the cost of the previous round of "Each candidate's border will be fully coded" but does not guarantee that a minimum global solution can be found. `CPUWeightBytes` is sorted weight, not an actual time-consuming model.

<a id="完整-edf-对照"></a>

### 完整 EDF 对照 / Full EDF Contrast

使用 5 个本地完整 EDF，读取原始数字样本。两组均逐通道、按原有 10/30/60 秒物理窗口编码；对照基线是 `BlockCodecSmallest`，未启用跨通道 bundle。表中计入每段 24 字节头部，**不代表完整 EDB 文件大小**。

Using 5 locally complete EDFs to read original digital samples. Both groups are channel-by-channel, coded by the original 10/30/60 second physical window; against a baseline, `BlockCodecSmallest`, cross-channel bundle is not enabled. The table includes each paragraph 24 byte header, **does not represent full EDB file size**.

```bash
cd eegdb-storage
EEGDB_BENCH_EDF_DIR=/path/to/recordings \
GOMAXPROCS=4 go test ./internal/sstable \
  -run '^TestJointSegmentBenchmark$' -count=1 -timeout=20m -v
```

| EDF | 基线字节<br>Baseline bytes | 规划字节<br>Planning bytes | 节省<br>Savings | 接受切点<br>Accept point | 编码时间倍数<br>Encoding time multiples |
|---|---:|---:|---:|---:|---:|
| S001_merged | 24,761,966 | 24,761,966 | 0 | 0 | 1.91× |
| 关闭_eyes_ch8_1000hz_ND8_1<br>close_eyes_ch8_1000hz_ND8_1 | 1,065,108 | 1,065,108 | 0 | 0 | 1.86× |
| 舞曲_ch8_1000hz_ND8_1<br>dance_ch8_1000hz_ND8_1 | 2,018,518 | 2,018,443 | 75 | 2 | 1.82× |
| 诗歌_ch8_1000hz_ND8_2<br>poetry_ch8_1000hz_ND8_2 | 1,836,923 | 1,836,834 | 89 | 1 | 1.99× |
| 无法阻止 _ch8_1000hz_ND8_1<br>unstoppable_ch8_1000hz_ND8_1 | 1,786,435 | 1,786,435 | 0 | 0 | 2.02× |
| **合计**<br>**Total** | **31,468,950** | **31,468,786** | **164（0.00052%）** | **3** | **1.91×** |

其中一个接受的切点发生了编码器切换。所有区间均逐样本无损回读通过。联合规划在这批 EDF 上可以工作，但收益远小于规划开销；不应作为默认 storage 写入方案。此前直接把同一通道多个 chunk 放进一个 EDB block 的尝试会出现回读缺失，因此本实验没有把多段计划落成 EDB。

One of the accepted cut points is encoded. All areas are sample-by-sample. Joint planning works on the EDF, but pays much less than planned expenses; it should not be written as a default story. Attempts to place more than one chunk in the same channel directly into an EDB block were missing, so this experiment did not turn multiple plans into EDBs.

当前原型只覆盖原始 INT16/INT24。EDF 量程派生的 FLOAT32/FLOAT64 在上一轮实验里几乎全部胜出于精确整数化路径，Gorilla 切段收益很小；本规划器未加入浮点估算。若继续优化，应优先减少全窗基线与规划阶段的重复画像，并在真正无法精确整数化的原生浮点 EEG 上验证。

The current prototype covers only the original INT16/INT24. EDF Quantum-derived FLOAT32/ FLOAT64 won almost entirely in the last round of experiments because of an accurate integer path, with very little benefit from Gorilla cut; this planner does not include a floating point estimate. If it continues to be optimized, priority should be given to reducing duplicate images of window-wide baselines and planning stages and to verifying them on the genuinely integer primary float EEG.
