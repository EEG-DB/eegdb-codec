<a id="eegdb-codec-benchmark-详解"></a>

# EEGDB Codec Benchmark 详解 / EEGDB Codec Benchmark

本文档解释 `test/bench/eeg_benchmark_test.go` 中的 benchmark：它测试了 什么、如何运行、每个输入参数及输出指标分别代表什么，以及如何正确比较结果。

This document explains the benchmark in `test/bench/eeg_benchmark_test.go`: it tested what, how to run, what each input parameter and output indicator represents, and how to compare the results correctly.

<a id="测试对象"></a>

## 测试对象 / Test Object

当前 benchmark 按数据类型和编码性质分组，覆盖仓库中的全部 EEG 波形压缩方式：

Current benchmark groups by data type and coding nature, covering all EEG wave-form compressions in the warehouse:

| 分组<br>Group | 编码器<br>Codec | 说明<br>Annotations |
| --- | --- | --- |
| INT16 单通道无损<br>INT16 single channel undamaged | `delta-bitpack` | 分段 Delta + BitPack<br>Delta + BitPack |
| INT16 单通道无损<br>INT16 single channel undamaged | `delta-lz4` | Delta + BitPack 后使用 LZ4<br>Use LZ4 after Delta + BitPack |
| INT16 单通道无损<br>INT16 single channel undamaged | `delta-zstd` | Delta + BitPack 后使用 Zstd<br>Use Zstd after Delta + BitPack |
| INT16 单通道无损<br>INT16 single channel undamaged | `adaptive-rice` | 分区自适应时间预测与 Rice 编码<br>Partition self-adaptation time projections and Rice encoding |
| INT16 单通道无损<br>INT16 single channel undamaged | `lpc-rice` | 分区多阶线性预测与 Rice 残差编码<br>Block Multiscale Linear Forecasts and Rice Discrepancies Encoding |
| INT16 单通道无损<br>INT16 single channel undamaged | `flac` | 单通道 FLAC<br>Single channel FLAC |
| INT16 单通道无损<br>INT16 single channel undamaged | `wavpack` | 单通道 WavPack<br>Single channel WavPack |
| INT16 策略<br>INT16 Policy | `fast` / `balanced` / `smallest` | 分别优化速度、综合成本和最小 payload<br>Optimized speed, combined cost and minimum payload |
| INT16 多通道无损<br>INT16, multiple access. | `multi-channel-rice` | 以通道 0 为公共参考的通道残差 Rice<br>Channel Zero for public reference, Rice. |
| INT16 多通道无损<br>INT16, multiple access. | `graph-rice` | 自适应父通道和 Q12 线性系数残差 Rice<br>Self-adaptation of & Q12 linear coefficients to parent path, Rice |
| INT16 多通道无损<br>INT16, multiple access. | `multi-channel-flac` | 多通道 FLAC，单 bundle 最多 8 通道<br>Multi-channel FLAC, single bookle maximum 8 channel |
| INT16 有损<br>INT16 Damage | `dwt-lossy` | Haar DWT 阈值压缩，使用默认参数<br>Haar DWT threshold compression, using default parameters |
| INT16 有损<br>INT16 Damage | `dct-lossy` | DCT 稀疏系数压缩，使用默认参数<br>DCT thinness coefficient compression, using default parameters |
| FLOAT32 无损<br>FLOAT32 No damage | `gorilla-raw` | 原始 Gorilla XOR bitstream<br>Original Gorilla XOR bitstream |
| FLOAT32 无损<br>FLOAT32 No damage | `gorilla-lz4` | Gorilla 后使用 LZ4<br>Gorilla after use LZ4 |
| FLOAT32 无损<br>FLOAT32 No damage | `gorilla-zstd` | Gorilla 后使用 Zstd<br>Gorilla after Zstd |
| FLOAT32 策略<br>FLOAT32 Policy | `gorilla-best` | 在 Gorilla 的块压缩候选中选择较小结果<br>Select a smaller result in Gorilla's block compression candidate |
| FLOAT32 有损<br>FLOAT32 Impairment | `uv0.1-best` | 以 0.1 µV 步长量化，再选择内部 PCM codec<br>Quantify by 0.1 μV step length, select internal PCM codec |
| INT24 无损<br>INT24 No damage | `frame-bitpack` | 基值加定宽 offset bit packing<br>Base Widening |

`adaptive-rice` 将每个通道独立编码；`graph-rice` 将多个通道放入同一个 bundle， 并允许通道选择之前的通道作为父通道。不同数据类型的原始字节数分别按 INT16 的 2 字节、INT24 的 3 字节和 FLOAT32 的 4 字节计算，不能直接用绝对 payload 字节数 跨类型比较。

`adaptive-rice` encodes each channel; `graph-rice` places multiple channels in the same bookle and allows the channel to select the channel before it as a parent channel. The original bytes for different data types are calculated using 2 byte of INT16, 3 byte of INT24 and 4 byte of FLOAT32, which cannot be compared directly with absolute payload bytes over type.

EVENT 字典/RLE 和 INT64 Delta-of-Delta + Simple8b 用于事件与时间戳等辅助数据， 不是 EEG 波形压缩，因此不放入本波形 benchmark。

EVENT Dictionary/RLE and INT64 Delta-of-Delta + Simple8b are used for ancillary data such as event and time stamp, not EEG wave-shaped compression and therefore do not enter this waveform benchmark.

在 API 支持的情况下，每种编码器包含三个子测试：

With API support, each encoder contains three subtests:

| 子测试<br>Subtest | 实际执行的工作<br>Work actually performed | 主要回答的问题<br>Principal questions to be answered |
| --- | --- | --- |
| `encode` | 编码全部通道和全部采样点<br>Encoding All Channels and All Sample Points | 数据导入或归档的编码成本是多少？<br>What is the cost of coding data import or archiving? |
| `decode-full-all-channels` | 完整解码全部通道<br>Full Decoding All Channels | 全量扫描、导出或分析有多快？<br>How fast is full scan, export or analysis? |
| `decode-range-1s-one-channel` | 从最后一个通道读取一秒窗口<br>Read a second window from the last channel | 交互式时间范围查询有多快？<br>How fast are interactive time-frame queries? |

范围读取特意选择最后一个通道。对于 Graph Rice，该通道可能依赖一个或多个 父通道，因此测试会包含依赖重建成本，而不是只测试不依赖其他通道的根通道。

Range reading specifically selects the last channel. For Graph Rice, this channel may rely on one or more parent channels, so that the test will include reliance on reconstruction costs rather than only testing root corridors that do not depend on other corridors.

解码测试开始计时前已经完成编码，因此解码耗时不包含编码和测试数据初始化。 正确性验证和质量指标计算也位于计时区间之外。

The code has been completed before the decoded test starts to count, so it takes time to decode without coding and initialization of test data.

Gorilla 和 DWT/DCT 当前没有真正的局部范围解码，因此其范围测试名带有 `full-scan`：它们会完整解码一个通道后再截取一秒窗口。这一成本是实际 API 行为， 不能和具备分区随机访问能力的 codec 混为一谈。

Gorilla and DWT/DCT do not currently have a real local-scale decode, so the range test name has `full-scan`: They will decode a channel and intercept a window for one second. This cost is actual API behavior that cannot be confused with codec, which has random access to partitions.

<a id="输入数据"></a>

## 输入数据 / Enter Data

<a id="内置合成数据"></a>

### 内置合成数据 / Internal Synthetic Data

没有设置数据集环境变量时，benchmark 会生成固定的 EEG-like 数据：

Benchmark generates fixed EEG-like data when no environmental variable of the data set is set:

- 19 个通道<br>19 corridors
- 每通道 4096 个采样点<br>4096 sampling points per channel
- 256 Hz 采样率<br>256 Hz Sampling Rate
- 包含 10 Hz 和 2 Hz 正弦分量<br>Include 10 Hz and 2 Hz sine fractions
- 包含少量随通道变化的缩放和确定性噪声<br>Include a small amount of zooming and certainty noise as the channel changes

内置数据适合快速验证，以及在同一台机器上比较两个代码版本，但不能代替具有 代表性的真实 EEG 数据集。

The built-in data are suitable for rapid validation and comparison of two code versions on the same machine, but cannot replace a representative real EEG data set.

运行命令：

Run command:

```bash
GOCACHE=/tmp/eegdb-codec-gocache \
go test ./test/bench/... \
  -run '^$' \
  -bench BenchmarkEEGCodecs \
  -benchmem \
  -benchtime=2s \
  -count=5
```

<a id="真实-eeg-数据"></a>

### 真实 EEG 数据 / Real EEG Data

真实输入目前必须满足：

Real input must now satisfy:

- 无文件头的原始二进制文件<br>Original binary file without header
- 小端序<br>Small Order
- INT16 采样值<br>INT16 Sample Value
- 多通道按采样时刻交错排列<br>Multi-channel staggered by sampling time

三通道文件的排列方式为：

The three channel files are organized as follows:

```text
ch0_sample0, ch1_sample0, ch2_sample0,
ch0_sample1, ch1_sample1, ch2_sample1,
...
```

运行示例：

Run Example:

```bash
EEGDB_BENCH_INT16=/data/recording.raw \
EEGDB_BENCH_CHANNELS=19 \
EEGDB_BENCH_RATE=256 \
GOCACHE=/tmp/eegdb-codec-gocache \
go test ./test/bench/... \
  -run '^$' \
  -bench BenchmarkEEGCodecs \
  -benchmem \
  -benchtime=2s \
  -count=5
```

环境变量说明：

Description of environmental variables:

| 环境变量<br>Environmental variables | 含义<br>Meaning | 要求<br>Request |
| --- | --- | --- |
| `EEGDB_BENCH_INT16` | 原始 INT16 EEG 文件路径<br>Original INT16 EEG file path | 不设置时使用内置数据<br>Use inline data when setting up |
| `EEGDB_BENCH_CHANNELS` | 文件中的交错通道数<br>Number of staggered paths in files | 使用真实数据时必须大于 0<br>Use real data must be greater than 0 |
| `EEGDB_BENCH_RATE` | 采样率，单位 Hz<br>Sample rate, Hz | 缺失或无效时默认为 256<br>Default for missing or invalid 256 |
| `GOCACHE` | Go 编译缓存路径<br>Go Compile Cache Path | 受限环境中建议使用 `/tmp/eegdb-codec-gocache`<br>Recommended use of `/tmp/eegdb-codec-gocache` in restricted environments |

每通道采样数按下面的公式计算：

Samples per channel are calculated using the following formula:

```text
每通道采样数 = 文件字节数 / 2 / 通道数
```

其中 `2` 是每个 INT16 采样值占用的字节数。输入应由完整的多通道采样帧组成； 无法组成完整帧的尾部字节不会进入 benchmark。

Of which `2` is the number of bytes occupied by each INT16 sample value. The input should consist of a full multi-channel frame; the end byte that cannot form the complete frame does not enter benchmark.

<a id="多数据集一键跑表推荐发版前"></a>

### 多数据集一键跑表（推荐发版前） / Multiset One Key Run Table (before Recommended Release)

用清单列出若干「实验切片」，脚本逐个设置环境变量跑同一套 `BenchmarkEEGCodecs`，并汇总 encode 的 `ratio` / `bits/sample`。

Lists a few "experimental slices" with scripts setting the same set of environment variables. `BenchmarkEEGCodecs` , and summary of encode `ratio`  /  `bits/sample` 。

1. 复制示例清单并填本地真实路径（勿提交隐私数据）：<br>Copy the list of examples and fill in a local real path (do not submit privacy data):

```bash
cp test/bench/datasets.example.tsv test/bench/datasets.tsv
# 编辑 datasets.tsv：resting / artifact / dense_mc / high_rate / paradigm2 …
```

2. 冒烟（合成 + 已填路径的数据集，`1x`）：<br>Smoke (synthesis + filled path data set, `1x`):

```bash
make bench-datasets
# 或
./scripts/bench-datasets.sh test/bench/datasets.tsv
```

3. 发版对比（更稳）：<br>Release comparison (more steady):

```bash
BENCH_TIME=2s BENCH_COUNT=5 \
BENCH_MANIFEST=test/bench/datasets.tsv \
make bench-datasets
```

输出默认在 `/tmp/eegdb-codec-bench-runs/<timestamp>/`：

Output default at `/tmp/eegdb-codec-bench-runs/<timestamp>/`:

| 文件<br>Documentation | 内容<br>Contents |
| --- | --- |
| `summary.md` | encode 压缩率对照表<br>Encode Compression Control Table |
| `summary.tsv` | 全量子测试指标（可再透视）<br>Full Quantum Test Indicator (Re-readable) |
| `<name>.log` | 每个数据集的完整 `go test` 输出<br>Complete `go test` output for each data set |

清单缺文件的行会 `SKIP` 并继续，方便先只填一部分真实数据。

Checklist missing files will be `SKIP` and continue to make it easier to fill in only a part of the real data first.

建议多样性见 `datasets.example.tsv` 注释；跨数据集优先比较 `ratio` / `bits/sample` / 质量指标，少直接比绝对 `ns/op`。

For suggested diversity see `datasets.example.tsv` Note; priority cross-data set comparison `ratio` / `bits/sample` / Quality indicator, less than absolute `ns/op`.

<a id="go-benchmark-命令参数"></a>

## Go benchmark 命令参数 / Go benchmark command parameters

| 参数<br>Parameters | 含义<br>Meaning |
| --- | --- |
| `./test/bench/...` | 只构建并运行 benchmark 包<br>Only benchmark packages constructed and run |
| `-run '^$'` | 不匹配任何普通单元测试，只运行 benchmark<br>Do not match any generic unit tests, only benchmark |
| `-bench BenchmarkEEGCodecs` | 运行 EEG codec benchmark 及其全部子测试<br>Run EEG codec benchmark and all its subtests |
| `-benchmem` | 输出每次操作的内存分配字节数和分配次数<br>Output number of memory assigned bytes and times allocated for each operation |
| `-benchtime=2s` | 让 Go 为每个子测试选择足够的迭代次数，使计时约持续两秒<br>Let Go select a sufficient number of iteratives for each subtest to last about two seconds |
| `-count=5` | 每个 benchmark 重复运行五轮，用来观察结果波动<br>Five rounds per benchmark to observe fluctuations in results |

只想快速确认 benchmark 能否运行时，可以让每个操作只执行一次：

Just want to quickly confirm whether benchmark can run only once for each operation:

```bash
go test ./test/bench/... -run '^$' -bench BenchmarkEEGCodecs -benchtime=1x
```

`1x` 不适合得出稳定的性能结论，因为启动噪声、CPU 频率和系统调度会对单次 测量产生较大影响。

`1x` is not suitable for a stable performance conclusion because the initiation of noise, CPU frequencies and system movements will have a significant impact on single measurements.

只运行指定编码器或指定操作：

Only run specified encoder or specified operation:

```bash
# 只测试 Adaptive Rice
go test ./test/bench/... -run '^$' \
  -bench 'BenchmarkEEGCodecs/adaptive-rice/' -benchmem

# 只测试 LPC-Rice
go test ./test/bench/... -run '^$' \
  -bench 'BenchmarkEEGCodecs/int16-lossless/lpc-rice/' -benchmem

# 只测试 Graph Rice 的范围读取
go test ./test/bench/... -run '^$' \
  -bench 'BenchmarkEEGCodecs/graph-rice/decode-range-1s-one-channel$' -benchmem
```

<a id="输出示例"></a>

## 输出示例 / Examples of outputs

一行结果可能如下：

The results in one line could be as follows:

```text
BenchmarkEEGCodecs/graph-rice/encode-12  20  71945102 ns/op  2.16 MB/s  4.035 bits/sample  3.965 ratio  31880064 B/op  41022 allocs/op
```

<a id="benchmark-名称与-cpu-后缀"></a>

### Benchmark 名称与 CPU 后缀 / Benchmark name and CPU suffix

`BenchmarkEEGCodecs/graph-rice/encode` 表示编码器和具体操作。

`BenchmarkEEGCodecs/graph-rice/encode` indicates the encoder and specific operations.

末尾的 `-12` 是 `GOMAXPROCS`，不是 EEG 通道数，也不表示编码器内部一定使用了 12 个工作线程。

`-12` at the end is `GOMAXPROCS`, not the number of EEG channels, and does not mean that 12 workspaces are used inside the encoder.

<a id="迭代次数"></a>

### 迭代次数 / Number of Times

名称后面的整数是 Go 实际执行的计时操作次数。一次操作的含义取决于子测试：

The integer after the name is the number of timed operations actually performed by Go. The meaning of an operation depends on a subtest:

- `encode`：完整编码一次输入记录；<br>`encode`: Full encoded one-time input record;
- 完整解码：完整解码所有通道一次；<br>Complete decoding: complete decoding of all corridors once;
- 范围解码：读取一个通道的一秒窗口一次。<br>Range decode: Read a one-second window of a channel once.

### `ns/op`

每次操作耗费的纳秒数，越低越好。

The lower the number of nanoseconds per operation, the better.

对于范围读取，它近似表示一次 codec 查询延迟，但不包含磁盘 I/O、数据库索引、 网络传输和应用层复制。

For range reading, it approximates that a codec query is delayed but does not contain disk I/O, database index, network transfer and application layer reproduction.

### `MB/s`

每秒处理的未压缩信号字节数，越高越好。Go 根据 `ns/op` 和 benchmark 设置的 处理字节数计算：

Uncompressed signal bytes processed per second, as high as possible. Go calculates according to the processing bytes set by `ns/op` and benchmark:

```text
完整编码或解码字节数 = 通道数 × 每通道采样数 × 2
范围读取字节数       = 一秒窗口采样数 × 2
```

因此这里表示信号吞吐率，不是压缩文件的磁盘读写速度。

So here is the signal oscillation rate, not the speed of the disk reading and writing of a compressed document.

### `ratio`

无损压缩比：

No-lose compression ratio:

```text
ratio = 未压缩字节数 / 压缩字节数
```

越高越好。例如 `3.965 ratio` 表示压缩 payload 大约是原始 INT16 信号的 `1 / 3.965 = 25.2%`。

The higher the better. For example, `3.965 ratio` means payload is about `1 / 3.965 = 25.2%` of the original INT16 signal.

该指标只统计 codec 返回的 payload，不包含数据库、SSTable、文件系统或网络的 外层封装开销。

This indicator only counts the payload returned by codec and does not contain outer envelopes for databases, stables, file systems or networks.

### `bits/sample`

每个标量通道采样点平均占用的压缩位数：

The average number of places to be occupied by the sampling point per sample channel:

```text
bits/sample = 压缩字节数 × 8 / 所有通道的总采样数
```

越低越好。原始 INT16 是 16 bits/sample，因此 `4.035 bits/sample` 对应的压缩比 约为 `16 / 4.035 = 3.97x`。

The lower the better. Original INT16 is 16 bits/sample, so `4.035 bits/sample` corresponds to about `16 / 4.035 = 3.97x`.

Graph Rice 的 bundle 元数据、分区头、父通道索引、预测系数和校验码都包含在这个 指标中，因为它们均属于实际保存的 codec payload。

Graph Rice's bundle metadata, partition headers, parent-channel indexes, predictive coefficients and validation codes are included in this indicator because they all belong to actually saved code payload.

### `B/op`

每次操作累计发生的堆内存分配字节数，越低通常意味着垃圾回收压力越小。

The lower the number of memory allocation bytes accumulated from each operation, the less usually means that the pressure on waste recovery is smaller.

它表示累计分配量，不等于峰值常驻内存。一次操作可以重复申请和释放同一块内存， 因此 `B/op` 可能高于运行期间的最大实际占用。

It means that the cumulative amount of the assigned amount does not equal to the peak permanent memory. A single operation can duplicate a request and release the same memory, so `B/op` may be higher than the maximum actual occupancy during operations.

### `allocs/op`

每次操作发生的堆内存分配次数。对于高并发和低延迟场景，减少分配次数通常有助于 降低垃圾回收开销和尾延迟。

The number of stack memory allocations that occur at each operation. For high co-production and low delay scenarios, a reduction in the number of distributions usually helps to reduce waste recovery costs and tailing delays.

### `samples/read`

每次范围读取返回的标量采样点数量，通常等于一秒的数据：

The number of sample points returned per range is usually equal to one second's data:

```text
samples/read = round(采样率)
```

如果整段记录不足一秒，则读取完整记录。这个字段用于确认不同数据集和采样率下每次 查询的实际工作量。

If the entire paragraph is recorded in less than one second, read the complete record. This field is used to confirm the actual workload of each query under different datasets and sampling rates.

### `rmse`

原始信号和解码信号之间的均方根误差：

An average root error between the original signal and the coded signal:

```text
RMSE = sqrt(sum((原始值 - 解码值)^2) / 采样数)
```

对于无损编码，结果必须为 0。非零结果表示数据损坏或 codec 实现存在错误；对于 有损编码，RMSE 用来衡量重建失真，越低越好，但必须结合信号量程和其他质量指标。

For no-lose coding, the result must be 0. Non-zero results indicate that there is an error in data damage or codec; for impairment of the coding, RMSE measures reconstruction distortion as low as possible, provided it is combined with a signal mass range and other quality indicators.

### `max-error`

全部采样点中最大的绝对重建误差。对于无损编码，该值必须为 0。

The largest absolute reconstruction error in all sampling sites. For no-lose coding, the value must be zero.

### `prd-percent`

百分比均方根差：

Percentage difference:

```text
PRD = 100 × sqrt(误差能量 / 原始信号能量)
```

该指标只在有损完整解码测试中报告，越低越好。它比绝对 RMSE 更方便比较幅值范围 不同的记录，但仍不能代替频带功率和下游任务质量评估。

This indicator is reported only in complete decoded tests, as low as possible. It compares the range with different records more easily than absolute RMSE, but it still does not replace frequency-band power and downstream mission quality assessments.

质量指标只显示在完整解码行，因为该测试重建了整段记录。包中的 `EEGQuality` 还支持 PRD、SNR、相关系数和 EEG 频带功率误差，可供后续有损 codec benchmark 使用。

Quality indicators are shown only in full decoded lines, as the test has recreated the entire record. `EEGQuality` in the package also supports PRD, SNR, related coefficients and EEG frequency band power error for subsequent impairment of code benchmark.

<a id="如何解读和比较结果"></a>

## 如何解读和比较结果 / How to interpret and compare results

压缩是多目标权衡，不应只根据一个指标排名：

Compression is a multi-target trade-off and should not be ranked on the basis of only one indicator:

- 在线导入通常优先关注编码 `MB/s`、`B/op` 和延迟。<br>Online imports usually give priority to coding `MB/s`, `B/op` and delays.
- 冷数据归档通常优先关注 `ratio` 或 `bits/sample`。<br>Cold data archiving usually gives priority to `ratio` or `bits/sample`.
- 交互式波形浏览通常优先关注范围读取的 `ns/op` 和内存分配。<br>Interactive wave browsing usually gives priority to `ns/op` and memory distribution in the range read.
- 批量导出和分析通常优先关注完整解码 `MB/s`。<br>Batch export and analysis usually gives priority to the complete decodement `MB/s`.
- 有损压缩还必须满足质量限制，不能只比较压缩比。<br>Impairment of compression must also meet quality limits and not be limited to a more condensed ratio.

只有在数据集、机器、Go 版本、电源模式、`GOMAXPROCS` 和运行命令一致时，结果才 适合直接比较。建议：

Only when data sets, machines, Go version, power mode, `GOMAXPROCS` and running commands are consistent do the results fit for direct comparison. Suggest:

1. 使用 `-benchtime=2s -count=5` 或更长时间运行。<br>Runs with `-benchtime=2s -count=5` or longer.
2. 测试期间避免执行其他 CPU 密集任务。<br>Avoid other CPU intensive tasks during testing.
3. 比较多次结果的中位数和波动，不只选最快的一次。<br>Compare the medians and fluctuations of multiple results, not just the fastest.
4. 使用多份 EEG 数据，覆盖不同导联、采样率、伪迹和临床状态。<br>Multiple EEG data are used to cover different conductors, sampling rates, pseudonyms and clinical states.
5. 发布结果时同时记录原始数据说明、机器环境和完整 benchmark 命令。<br>The results are published with the original data description, machine environment and complete benchmark command.

<a id="当前范围与限制"></a>

## 当前范围与限制 / Current scope and limitations

- 输入目前只支持交错、小端序、无头 INT16 原始数据。<br>Enter the original INT16 data that is currently only supported by staggering, small-end sequences and headless.
- 测试的是内存中的 codec 工作，不包含磁盘和网络 I/O。<br>The test is for memory codec jobs, which do not contain disks and networks I/O.
- 当前不报告峰值内存；`B/op` 是累计堆分配量。<br>No peak memory is currently reported; `B/op` is the cumulative stack of allocations.
- 一秒范围测试读取最后一个通道，并在不同迭代中确定性地改变窗口起点。<br>The one-second range is tested to read the last channel and changes the starting point of the window with certainty in different trajectories.
- 内置数据是确定性的，但不具有临床代表性。<br>The built-in data are definitive but not clinically representative.
- DWT/DCT 的范围读取和 Gorilla 范围读取会完整解码通道，输出名称带 `full-scan`。<br>The DWT/DCT range and Gorilla range read complete decoding channels with the output name `full-scan`.
- Multi-channel FLAC 最多支持 8 个通道；输入通道更多时只测试前 8 个，并按这 8 个 通道重新计算吞吐率和压缩比。<br>Multi-channel FLAC supports a maximum of 8 channels; only the first 8 are tested when more channels are entered and recalculates the throughput rate and compression ratio for these eight channels.
- 当前有损 benchmark 报告 RMSE、PRD 和最大误差；完整 EEG 频带质量评估仍应通过 `EEGQuality` 在代表性数据集上单独执行。<br>Current damage to benchmark report RMSE, PRD and maximum error; complete EEG frequency band quality assessment should still be implemented separately on representative data sets through `EEGQuality`.
