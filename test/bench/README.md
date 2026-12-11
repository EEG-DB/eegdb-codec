# Benchmarks

使用完整频道中真正的适应性切入点比较编码版本 :

Compare codec versions using the real adaptive entry points on complete channels:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings GOMAXPROCS=4 GOWORK=off \
  go test ./test/bench -run '^TestRealAlgorithmBenchmark$' -count=1 -timeout=45m -v
```

这是算法比较: 它使用实际的 `Balanced` 和 `Smallest` 选择器将每个完整的原始数字通道传递给 `EncodeInt16SamplesWithCodec` 或 `EncodeInt32SamplesWithCodec`。 所有内部分区和编码候选人都是由执行所选择的。 它不会预剪 1/16/30/60 第二个输入窗口, 强制使用一个算法或使用一个详尽的甲骨文。 源样本率被保留, 包括混合速率文件; 注释被排除在外 。 `EEGDB_BENCH_MAX_WINDOWS` 不切除这个基准 。

This is the algorithm comparison: it passes each complete original digital channel to `EncodeInt16SamplesWithCodec` or `EncodeInt32SamplesWithCodec`, using the actual `Balanced` and `Smallest` selectors. All internal partitions and codec candidates are chosen by the implementation. It does not pre-cut 1/16/30/60 second input windows, force an algorithm or use an exhaustive oracle. Source sample rates are preserved, including mixed-rate files; annotations are excluded. `EEGDB_BENCH_MAX_WINDOWS` does not truncate this benchmark.

每个 `ALGORITHM_RESULT` JSON 线路包括原始字节、 编码有效载荷字节、 编码/ 解码时间, 以及每个通道的实际所选算法、 样本数和有效载荷校验和。 完整的圆通等值检查、 解析和校验和都是外部时间。 这些是编码测量, 而不是封闭的 SSTable 大小或数据库吞吐量。 请对照明确的 Git 基线和同一输入上的工作树运行相同的套接字, 重复至少三次, 并比较中位数; 存储窗口实验是单独的控制 。

Each `ALGORITHM_RESULT` JSON line includes raw bytes, codec payload bytes, encode/decode time, and the actual selected algorithm, sample count and payload checksum for every channel. Complete round-trip equality checks, parsing and checksums are outside timing. These are codec measurements, not closed SSTable sizes or database throughput. Run the identical harness against an explicit Git baseline and the working tree on the same inputs, repeat at least three times, and compare median times; storage-window experiments are separate controls.

原始的EDF/BDF数字样本(不校正、DC去除或定量):

Original EDF/BDF digital samples (no calibration, DC removal or quantization):

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench BenchmarkDigitalEDF -benchtime=1x -count=3 -benchmem
```

这个基准排除了注释信号,对照原始有符号的16/24位整数检查了完整和部分解码,以及相对于源样本宽度的编码字节、比特/样本和压缩比。Rice和LPC在两种格式中都使用其int32 API。计时排除了文件 I/O和验证。将记录保存在仓库外。混合速率信号集被拒绝。

This benchmark excludes annotation signals, checks full and partial decoding against the original signed 16/24-bit integers, and reports encoded bytes, bits/sample and compression ratio relative to the source sample width. Rice and LPC use their int32 APIs for both formats. Timing excludes file I/O and validation. Keep recordings outside the repository. Mixed-rate signal sets are rejected.

完整记录的适应性吞吐量,包括混合抽样率:

Full-recording adaptive throughput, including mixed sample rates:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings GOWORK=off \
  go test ./test/bench -run '^$' -bench '^BenchmarkRealEDFThroughput$' \
  -benchtime=1x -count=3 -benchmem
```

使用 `Balanced` 在一秒的块上, 每个样本速率都有单独的对齐的信道组。 它读取所有非注释数字 INT16/INT24 信号, 并在计时前验证每个标尺和选定的捆绑。 文件 I/ O 和校验被排除在计时之外。 它报告原始信号字节、 选定的有效载荷字节、 压缩比和分配计数, 而不进行详尽的甲骨文搜索。 每个重排选择器状态并覆盖全部记录; 在比较版本时使用重复运行的中位数 。 文件框架和文件系统写入成本不包括在内 。

This uses `Balanced` on one-second chunks, with separate aligned channel groups for each sample rate. It reads all non-annotation digital INT16/INT24 signals and validates every scalar and selected bundle before timing. File I/O and validation are excluded from timing. It reports the raw signal bytes, selected payload bytes, compression ratio and allocation counts without exhaustive oracle search. Each iteration resets selector state and covers the full recording; use the median of repeated runs when comparing versions. Storage framing and filesystem write costs are not included.

生产形状适应性甲骨文基准(一秒钟储存块):

Production-shaped adaptive oracle benchmark (one-second storage chunks):

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench BenchmarkRealEDFOracle -benchtime=1x -count=1 -benchmem
```

EDF 信号使用 INT16 编码路径, BDF 信号使用 INT24。 对于每个块, 设置阶段会详尽地编码分级编码器和多通道的 Rice、 Graph Rice 和合格的 FLAC 捆绑。 甲骨文中还包括 `fast`、 `balanced` 和 `smallest` 所制作的缓存模型, 这些模型都覆盖了命令的分级序列。 计时结果报告显示分级/ 全球遗憾, 精确的字节大小命中率、 胜者再利用、 捆绑缓存/ 使用率、 算法分配、 字节和 Oracle 字节。 每个选定的分级和捆绑有效载荷在时间之前都会被解码和检查 。

EDF signals use the INT16 codec path and BDF signals use INT24. For each chunk, the setup phase exhaustively encodes the scalar codecs and the multi-channel Rice, Graph Rice and eligible FLAC bundles. The oracle also includes cached models produced by `fast`, `balanced` and `smallest` over the ordered chunk sequence. Timed results report scalar/global regret, exact byte-size hit rate, winner reuse, bundle cache/use rates, algorithm distribution, selected bytes and oracle bytes. Every selected scalar and bundle payload is decoded and checked before timing.

选择者诊断法将新探索与缓存执行区分开来:`explore-%`是重排候选选择的平面决定的份额;`estimate-bias-%`和`estimate-mae-%`比较了被校准的胜负估计值及其编码的有效载荷;`plan-oracle-hit-%`比较了计划中的信号编码符与精确的平面预告符;`explore-regret-%`/`cache-regret-%`将有效载荷损失归结于新决定与被缓存的胜者. 基准日志还打印出五个最常见的计划/算法错配.

Selector diagnostics separate fresh exploration from cached execution: `explore-%` is the share of scalar decisions that reran candidate selection; `estimate-bias-%` and `estimate-mae-%` compare the calibrated winning estimate with its encoded payload; `plan-oracle-hit-%` compares the planned signal codec with the exact scalar oracle; and `explore-regret-%` / `cache-regret-%` attribute payload loss to fresh decisions versus cached winners. The benchmark log also prints the five most frequent planned/oracle algorithm mismatches.

对于一个快速代表跑步,在不改变其一秒块大小的情况下,将每次录制都封住:

For a quick representative run, cap each recording without changing its one-second chunk size:

```bash
EEGDB_BENCH_MAX_WINDOWS=32 EEGDB_BENCH_EDF_DIR=/path/to/recordings \
  go test ./test/bench -run '^$' -bench BenchmarkRealEDFOracle -benchtime=1x
```

与实际适应性有效载荷比较实证演算:

Compare empirical entropy with actual adaptive payloads:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFEntropy$' -v -count=1
```

这个诊断计算了原始样本的零序插件香农活字,第一次差异和第二次差异,在平均通道之前将每个通道集中到整个记录中. 实际有效载荷使用一秒块并包括了编码元数据和捆绑描述符,不包括存储头. 这些边际活字估计不是entropy率或保证的编码下限: 有限样本偏差,非站点性,模型传输,块重排和跨通道上下文会影响比较. 一个大缺口建议用剩余分布和活字编码符进行实验; 它没有建立可实现的百分比节约.

This diagnostic computes zero-order plug-in Shannon entropy for original samples, first differences and second differences, pooling each channel over the entire recording before averaging channels. Actual payloads use one-second chunks and include codec metadata and bundle descriptors, excluding storage headers. These marginal entropy estimates are not entropy rates or guaranteed codec lower bounds: finite-sample bias, nonstationarity, model transmission, chunk resets and cross-channel context affect the comparison. A large gap suggests experiments with residual distributions and entropy coders; it does not establish an achievable percentage saving.

实验性补丁-德尔塔诊断比较了平地三角洲,预测性水稻,用瓦林特异性侧流进行低位包装,并在同一个一秒块上进行框架比特包装:

The experimental patched-delta diagnostic compares plain Delta, predictive Rice, low-bit packing with a varint exception side stream, and frame bitpacking over the same one-second chunks:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFPatchedDelta$' -v -count=1
```

它报告每个区块的平均签名最大值/ P90/ P99 宽度、 经验区块等宽度、 例外率、 常见可移动低位数以及实际有效载荷字节。 补丁有效载荷包括一个13字节头和例外位置/ 高位; 每个实验有效载荷都经过解码并对照输入进行检查。 实验格式和详尽的宽度搜索都是只测试的, 没有生产编码ID或性能保证。 短窗口的区块插入等可以强烈向下偏差; 不把它当作是可实现的大小 。

It reports average per-block signed delta max/P90/P99 widths, empirical block entropy, exception rate, common removable low bits, and actual payload bytes. Patched payloads include a 13-byte header and exception positions/high bits; every experimental payload is decoded and checked against its input. The experimental format and exhaustive width search are test-only, with no production codec ID or performance guarantee. Block plug-in entropy on short windows can be strongly downward biased; do not treat it as achievable size.

测试明确 Huffman 模型的传输和再利用在不见的后期数据上:

Test explicit Huffman model transmission and reuse on unseen later data:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFHuffman$' -v -count=1
```

这个实验比较了原始样本和第一次差异, 每一个样本与每块或共享的每道树。 在头32秒( 记录的大部分时间为四分之一) 上共享的树排, 然后被冻结。 未知的符号使用逃生 + 32- 位升。 树被串接、 独立读回、 所有有效载荷被绕行。 抓取的大小包括每个通道、 树长场、 和 8- 字节区块计数/ 第一值头等全部传输的树。 第二个大小包括培训前缀存储原始。 不指定生产转换/ 型ID 和外储框 。 基线尺寸在同一拖放上使用最小的平板选择, 并在训练前缀上加热; 捆绑不包含 。 报告的吞吐量是诊断墙- 小时堆积, 不是校正基准: 不包括共享培训/ 树木设置, 而不包括本地树构件和序/ 分隔。 既不使用适应模式更新, 也不直接暴露分配 。

This experiment compares original samples and first differences, each with per-block or shared per-channel trees. Shared trees train on the first 32 seconds (at most a quarter of the recording), then remain frozen for the holdout. Unknown symbols use escape + 32-bit literals. Trees are serialized, read back independently, and all payloads round-trip. Holdout sizes include the entire transmitted tree once per channel, tree length fields, and 8-byte block count/first-value headers. A second size includes the training prefix stored raw. Production transform/model IDs and outer storage framing are not specified. Baseline sizes use Smallest scalar selection on the same holdout, with selector warm-up over the training prefix; bundles are not included. Reported throughput is diagnostic wall-clock accumulation, not a calibrated benchmark: shared training/tree setup is excluded, while local tree building and serialization/parsing are included. Neither adaptive model updates nor raw fallback is used, exposing distribution drift directly.

练习索引化的共享模型,更新,精确回落大小,独立随机读取在一个独立的实验容器中:

Exercise indexed shared models, updates, exact-size fallback, and independent random reads in a standalone experimental container:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanArchive$' -v -count=1
```

`HXA1` 存储模型/数据记录,ID,12字节索引条目和16字节记录头,在记录元数据和有效载荷上标注了 CRC32。 数据记录显示它们的模型、 样本计数、 源宽度和回落算法。 一个索引块可以使用它的模型读取, 而无需对先前的样本进行解码。 这种格式只是实验性的测试固定图, 没有在生产中注册, 也没有 EEGDB 的电线清单。 Channel/time- to-recording mapping 仍然由调用者负责 。

`HXA1` stores model/data records, IDs, 12-byte index entries and 16-byte record headers with CRC32 over record metadata and payload. Data records identify their model, sample count, source width and fallback algorithm. An indexed block can be read using its model without decoding earlier samples. This format is only an experimental test fixture, not registered in production or the EEGDB wire manifest. Channel/time-to-record mapping remains the caller's responsibility.

前32秒使用现有的 Smallest scalar 路径。 之后64秒分组对基线有效载荷、 现有共享模型和专门在前32秒训练的新模型进行比较。 当Huffman不再小时, 每个区块都会掉回。 只有当组的节省超过模式传输成本和重用旧模型所节省的费用时, 才会发布新模型。 因此需要最多64秒的缓冲, 没有完整的记录外观。 每个组可以完全倒回; 完整的归档大小不能超过相同的框架的 scalar 基线 。 所有模型/ 索引/ 块管理及培训前缀都计算在内。 此比较不包括捆绑选择 。

The first 32 seconds use the existing Smallest scalar path. Later 64-second groups compare baseline payloads, the existing shared model, and a new model trained exclusively on the preceding 32 seconds. Each block falls back when Huffman is no smaller. A new model is published only if group savings exceed both model transmission cost and savings from reusing the old model. Thus decisions need up to 64 seconds of buffering, with no full-record lookahead. Every group can fall back entirely; full archive size must not exceed the same framed scalar baseline. All model/index/block overhead and the training prefix are counted. This comparison does not include bundle selection.

测试以决定性的洗牌顺序解码所有块, 重建每个被读取的引用树。 单独测试拒绝有效载荷/ 型号 CRC 错误、 无效的模型引用和截取 。 诊断编码时间包括基线选择、 培训和Huffman 两个候选者, 但不包括最终的存档序列化和文件 I/O。 解码时间包括模型加载、 解码和与原始样本的比较; 它不是一个校正的运算基准 。

The test decodes all blocks in a deterministic shuffled order, reconstructing the referenced tree on every read. Separate tests reject payload/model CRC errors, invalid model references and truncation. Diagnostic encode timing includes baseline selection, training and both Huffman candidates, but excludes the final archive serialization and file I/O. Decode timing includes model loading, decoding and comparison with original samples; it is not a calibrated throughput benchmark.

将Huffman/scalar/捆绑联合选择与相同的捆绑基线进行比较:

Compare joint Huffman/scalar/bundle selection with an identical bundle baseline:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanJoint$' -v -count=1
```

双方将MultiChannelRice、GraphRice和符合条件的FLAC捆绑与同样的Smallest scalar结果并列。 Bundle记录包含频道描述符,并且可以通过频道独立读取。 实验将混合的Huffman/fall back scalars与每个窗口的最佳衡量基准进行比较, 只有在它为每一个参考新模型支付节余时, 才会进行64秒的组合。 现有的表格可以不重复使用; 未使用的候选表格会被丢弃。 所有原始样本, 包括初始的32秒, 以及所有记录/index/ descriptor/ 模型成本都被计算在内。 每个输出通道/窗口都按洗涤出顺序并精确地读取出。 每一份记录索引包含, 但应用程序级的频道/时间映射和制作的EEGDB存储格式在此实验定格之外。 这是一个规模试验,其诊断吞吐量不能直接与生产选择的基准相比。

Both sides exhaustively measure MultiChannelRice, GraphRice and eligible FLAC bundles alongside the same Smallest scalar results. Bundle records contain channel descriptors and can be read independently by channel. The experiment compares mixed Huffman/fallback scalars with the best measured baseline per window, then commits a 64-second group only when its savings pay for every referenced new model. Existing tables may be reused without retransmission; unused candidate tables are discarded. All original samples, including the initial 32 seconds, and all record/index/descriptor/model costs are counted. Every output channel/window is read in shuffled order and compared exactly. The per-record index is included, but application-level channel/time mapping and the production EEGDB storage format are outside this experimental fixture. This is a size experiment with exhaustive candidate execution: its diagnostic throughput must not be compared directly with production selector benchmarks.

要测试更快的选取政策, 请设置 `EEGDB_HUFFMAN_JOINT_FAST=1` 用于同一命令。 这将用现有的可适应的捆绑选择器替换详尽的捆绑编码, 并重新使用其分级图。 在对它进行最多2048个过去差异的采样之前, 它需要经验式的<unk>加0. 75 比特/ 样本来击败前一组所测量的分级图大小 。 这是高压门, 不是等效约束 。 主动模型每256秒而不是每64秒被审计一次可能的替换 。 实际的有效载荷比较和组模型成本检查仍然决定是否执行 。

To test a faster selection policy, set `EEGDB_HUFFMAN_JOINT_FAST=1` for the same command. This replaces exhaustive bundle encoding with the existing adaptive bundle selector and reuses its scalar profiles. Before training it samples at most 2048 past differences and requires empirical entropy plus 0.75 bit/sample to beat the previous group's measured scalar size. This is a heuristic gate, not an entropy bound. Active models are audited for possible replacement every 256 seconds instead of every 64 seconds. Actual payload comparison and group model-cost checks still determine whether to commit.

快速政策有自己的适应-捆绑基线, 因此将**绝对存档字节** 与详尽的政策相比, 而不是将其保存百分比。 减少捆绑搜索可以增加一些记录的输出大小 。 两种政策都报告在培训、 scalar 编码、 Huffman 和捆绑编码方面花费的时间。 随机读取还有128 型 FIFO 缓存; 模型/数据 CRC 仍然在点击时被检查 。 缓存设置开始是空的, 树缺失被包含在报告的缓存读时间中。 缓存是通过模型计数, 而不是字节数预算。 这些仍然是实验政策和诊断时间, 而不是生产压缩默认的修改 。

The fast policy has its own adaptive-bundle baseline, so compare **absolute archive bytes** with the exhaustive policy rather than their saving percentages. Less bundle search can increase output size on some recordings. Both policies report time spent in training, scalar encoding, Huffman and bundle encoding. Random reads are additionally repeated with a bounded 128-model FIFO cache; model/data CRCs are still checked even on hits. Cache setup starts empty and tree misses are included in the reported cached-read time. The cache is by model count, not a byte-memory budget. These remain experimental policies and diagnostic timings, not changes to production compression defaults.

对于计量收益捆绑审计,设置`EEGDB_HUFFMAN_BUNDLE_AUDIT=1`(这也允许快速的Huffman培训政策 ) 。 全面审计衡量所有符合条件的捆绑候选人; 之后的窗口只编码被缓存的中标者,并将其精确大小与分级输出进行比较。 根据所计量的赢家/跑者比值, 审计间隔为8、16或64个窗口。 调整的分级预算超过5%, 改变的样本形状, 或观察到的捆绑比转移大于0.03, 触发了更早的审计。 在8个窗口之后, 对已编码到当前窗口的缓存候选人进行了审计。 在审计期间重新使用而不是两次编码。

For measured-benefit bundle auditing, set `EEGDB_HUFFMAN_BUNDLE_AUDIT=1` (this also enables the fast Huffman training policy). A full audit measures all eligible bundle candidates; subsequent windows encode only the cached winner and compare its exact size with scalar output. Audit intervals are 8, 16 or 64 windows according to the measured winner/runner-up margin. A change of more than 5% in the scalar budget, a changed sample shape, or an observed bundle ratio shift greater than 0.03 triggers an earlier audit. Negative choices are audited after eight windows. A cached candidate already encoded in the current window is reused during the audit rather than encoded twice.

If existing, already-transmitted Huffman models produce a mixed payload at
least 5% below the last observed bundle/scalar ratio, bundle encoding can be
skipped. At most eight consecutive windows may skip before a mandatory audit.
This prediction is heuristic; it cannot guarantee equivalence to exhaustive
search. Skipped windows use scalar output as the fallback baseline for group
accounting, so the logged baseline depends on the selected policy. Compare
absolute archive sizes across policies. Updated numbers and caveats are in
[历史实验记录](../../docs/EXPERIMENTS.md).

Formal SHF1 regression and Go benchmarks use the production API and are separate
from the experimental archives above:

```bash
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench \
  -run '^TestRealEDFSharedHuffmanProduction$' -v -count=1
EEGDB_BENCH_EDF_DIR=/path/to/recordings go test ./test/bench -run '^$' \
  -bench '^BenchmarkSharedHuffmanProduction$/S001' -benchtime=200ms -count=3 -benchmem
```

关于推出限制,见[the formal format/API](../../docs/SHARED_HUFFMAN.md)。

See [the formal format/API](../../docs/SHARED_HUFFMAN.md) for rollout constraints.

EEG 编码基准在此套件中存在 :

EEG codec benchmarks live in this package:

- `eeg_benchmark_test.go`——核心适应/绘图水稻基准和共用测试数据<br>`eeg_benchmark_test.go` — core adaptive/graph Rice benchmarks and shared fixtures
- `eeg_benchmark_all_test.go` — 额外的英寸16, 多通道、 丢失和浮点32 编码器<br>`eeg_benchmark_all_test.go` — additional int16, multichannel, lossy, and float32 codecs
- `datasets.example.tsv` — 多数据集显示模板( 复制到`datasets.tsv`)<br>`datasets.example.tsv` — multi-dataset manifest template (copy to `datasets.tsv`)

运行所有基准( 默认的合成固定) :

Run all benchmarks (synthetic fixture by default):

```bash
make bench
```

Or directly:

```bash
go test ./test/bench/... -run '^$' -bench BenchmarkEEGCodecs -benchmem
```

多数据集释放表(真剪接+合成):

Multi-dataset release table (real clips + synthetic):

```bash
cp test/bench/datasets.example.tsv test/bench/datasets.tsv
# fill local INT16 raw paths, then:
BENCH_MANIFEST=test/bench/datasets.tsv make bench-datasets
```

关于方法和解释,见[BENCHMARK.md](../../docs/BENCHMARK.md)。

See [BENCHMARK.md](../../docs/BENCHMARK.md) for methodology and interpretation.
