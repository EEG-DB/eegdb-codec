# EEGDB Codec Benchmark 详解

本文档解释 `test/bench/eeg_benchmark_test.go` 中的 benchmark：它测试了
什么、如何运行、每个输入参数及输出指标分别代表什么，以及如何正确比较结果。

## 测试对象

当前 benchmark 按数据类型和编码性质分组，覆盖仓库中的全部 EEG 波形压缩方式：

| 分组 | Codec | 说明 |
| --- | --- | --- |
| INT16 单通道无损 | `delta-bitpack` | 分段 Delta + BitPack |
| INT16 单通道无损 | `delta-lz4` | Delta + BitPack 后使用 LZ4 |
| INT16 单通道无损 | `delta-zstd` | Delta + BitPack 后使用 Zstd |
| INT16 单通道无损 | `predictive-bitpack` | 每段自适应选择一阶或二阶预测并 BitPack |
| INT16 单通道无损 | `predictive-zstd` | 自适应预测 BitPack 后使用 Zstd |
| INT16 单通道无损 | `adaptive-rice` | 分区自适应时间预测与 Rice 编码 |
| INT16 单通道无损 | `flac` | 单通道 FLAC |
| INT16 单通道无损 | `wavpack` | 单通道 WavPack |
| INT16 策略 | `best` | 实际运行候选编码器并选择最小 payload |
| INT16 多通道无损 | `multi-channel-rice` | 以通道 0 为公共参考的通道残差 Rice |
| INT16 多通道无损 | `graph-rice` | 自适应父通道和 Q12 线性系数残差 Rice |
| INT16 多通道无损 | `graph-zstd` | 分段空间图预测与二阶时间残差，按样本交错后 Zstd |
| INT16 多通道无损 | `multi-channel-flac` | 多通道 FLAC，单 bundle 最多 8 通道 |
| INT16 有损 | `dwt-lossy` | Haar DWT 阈值压缩，使用默认参数 |
| INT16 有损 | `dct-lossy` | DCT 稀疏系数压缩，使用默认参数 |
| FLOAT32 无损 | `gorilla-raw` | 原始 Gorilla XOR bitstream |
| FLOAT32 无损 | `gorilla-lz4` | Gorilla 后使用 LZ4 |
| FLOAT32 无损 | `gorilla-zstd` | Gorilla 后使用 Zstd |
| FLOAT32 策略 | `gorilla-best` | 在 Gorilla 块压缩候选与原始浮点字节中选择较小结果 |
| FLOAT32 有损 | `uv0.1-best` | 以 0.1 µV 步长量化，再选择内部 PCM codec |
| INT24 无损 | `frame-bitpack` | 基值加定宽 offset bit packing |

`adaptive-rice` 将每个通道独立编码；`graph-rice` 将多个通道放入同一个 bundle，
并允许通道选择之前的通道作为父通道。不同数据类型的原始字节数分别按 INT16 的
2 字节、INT24 的 3 字节和 FLOAT32 的 4 字节计算，不能直接用绝对 payload 字节数
跨类型比较。

`delta-lz4`、`delta-zstd` 和 `best` 的策略入口还会比较固定宽一阶/二阶模残差。
固定宽表示虽然不如 BitPack 紧凑，却为 Zstd 保留了重复高字节模式；只有最终
payload 更小时才会被选择。

EVENT 字典/RLE 和 INT64 Delta-of-Delta + Simple8b 用于事件与时间戳等辅助数据，
不是 EEG 波形压缩，因此不放入本波形 benchmark。

在 API 支持的情况下，每种编码器包含三个子测试：

| 子测试 | 实际执行的工作 | 主要回答的问题 |
| --- | --- | --- |
| `encode` | 编码全部通道和全部采样点 | 数据导入或归档的编码成本是多少？ |
| `decode-full-all-channels` | 完整解码全部通道 | 全量扫描、导出或分析有多快？ |
| `decode-range-1s-one-channel` | 从最后一个通道读取一秒窗口 | 交互式时间范围查询有多快？ |

范围读取特意选择最后一个通道。对于 Graph Rice，该通道可能依赖一个或多个
父通道，因此测试会包含依赖重建成本，而不是只测试不依赖其他通道的根通道。

解码测试开始计时前已经完成编码，因此解码耗时不包含编码和测试数据初始化。
正确性验证和质量指标计算也位于计时区间之外。

Gorilla 和 DWT/DCT 当前没有真正的局部范围解码，因此其范围测试名带有
`full-scan`：它们会完整解码一个通道后再截取一秒窗口。这一成本是实际 API 行为，
不能和具备分区随机访问能力的 codec 混为一谈。

## 输入数据

### 内置合成数据

没有设置数据集环境变量时，benchmark 会生成固定的 EEG-like 数据：

- 19 个通道
- 每通道 4096 个采样点
- 256 Hz 采样率
- 包含 10 Hz 和 2 Hz 正弦分量
- 包含少量随通道变化的缩放和确定性噪声

内置数据适合快速验证，以及在同一台机器上比较两个代码版本，但不能代替具有
代表性的真实 EEG 数据集。

运行命令：

```bash
GOCACHE=/tmp/eegdb-codec-gocache \
go test ./test/bench/... \
  -run '^$' \
  -bench BenchmarkEEGCodecs \
  -benchmem \
  -benchtime=2s \
  -count=5
```

### 真实 EEG 数据

真实输入目前必须满足：

- 无文件头的原始二进制文件
- 小端序
- INT16 采样值
- 多通道按采样时刻交错排列

三通道文件的排列方式为：

```text
ch0_sample0, ch1_sample0, ch2_sample0,
ch0_sample1, ch1_sample1, ch2_sample1,
...
```

运行示例：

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

| 环境变量 | 含义 | 要求 |
| --- | --- | --- |
| `EEGDB_BENCH_INT16` | 原始 INT16 EEG 文件路径 | 不设置时使用内置数据 |
| `EEGDB_BENCH_CHANNELS` | 文件中的交错通道数 | 使用真实数据时必须大于 0 |
| `EEGDB_BENCH_RATE` | 采样率，单位 Hz | 缺失或无效时默认为 256 |
| `GOCACHE` | Go 编译缓存路径 | 受限环境中建议使用 `/tmp/eegdb-codec-gocache` |

每通道采样数按下面的公式计算：

```text
每通道采样数 = 文件字节数 / 2 / 通道数
```

其中 `2` 是每个 INT16 采样值占用的字节数。输入应由完整的多通道采样帧组成；
无法组成完整帧的尾部字节不会进入 benchmark。

### 多数据集一键跑表（推荐发版前）

用清单列出若干「实验切片」，脚本逐个设置环境变量跑同一套
`BenchmarkEEGCodecs`，并汇总 encode 的 `ratio` / `bits/sample`。

1. 复制示例清单并填本地真实路径（勿提交隐私数据）：

```bash
cp test/bench/datasets.example.tsv test/bench/datasets.tsv
# 编辑 datasets.tsv：resting / artifact / dense_mc / high_rate / paradigm2 …
```

2. 冒烟（合成 + 已填路径的数据集，`1x`）：

```bash
make bench-datasets
# 或
./scripts/bench-datasets.sh test/bench/datasets.tsv
```

3. 发版对比（更稳）：

```bash
BENCH_TIME=2s BENCH_COUNT=5 \
BENCH_MANIFEST=test/bench/datasets.tsv \
make bench-datasets
```

输出默认在 `/tmp/eegdb-codec-bench-runs/<timestamp>/`：

| 文件 | 内容 |
| --- | --- |
| `summary.md` | encode 压缩率对照表 |
| `summary.tsv` | 全量子测试指标（可再透视） |
| `<name>.log` | 每个数据集的完整 `go test` 输出 |

清单缺文件的行会 `SKIP` 并继续，方便先只填一部分真实数据。

建议多样性见 `datasets.example.tsv` 注释；跨数据集优先比较 `ratio` /
`bits/sample` / 质量指标，少直接比绝对 `ns/op`。

## Go benchmark 命令参数

| 参数 | 含义 |
| --- | --- |
| `./test/bench/...` | 只构建并运行 benchmark 包 |
| `-run '^$'` | 不匹配任何普通单元测试，只运行 benchmark |
| `-bench BenchmarkEEGCodecs` | 运行 EEG codec benchmark 及其全部子测试 |
| `-benchmem` | 输出每次操作的内存分配字节数和分配次数 |
| `-benchtime=2s` | 让 Go 为每个子测试选择足够的迭代次数，使计时约持续两秒 |
| `-count=5` | 每个 benchmark 重复运行五轮，用来观察结果波动 |

只想快速确认 benchmark 能否运行时，可以让每个操作只执行一次：

```bash
go test ./test/bench/... -run '^$' -bench BenchmarkEEGCodecs -benchtime=1x
```

`1x` 不适合得出稳定的性能结论，因为启动噪声、CPU 频率和系统调度会对单次
测量产生较大影响。

只运行指定编码器或指定操作：

```bash
# 只测试 Adaptive Rice
go test ./test/bench/... -run '^$' \
  -bench 'BenchmarkEEGCodecs/adaptive-rice/' -benchmem

# 只测试 Graph Rice 的范围读取
go test ./test/bench/... -run '^$' \
  -bench 'BenchmarkEEGCodecs/graph-rice/decode-range-1s-one-channel$' -benchmem
```

## 输出示例

一行结果可能如下：

```text
BenchmarkEEGCodecs/graph-rice/encode-12  20  71945102 ns/op  2.16 MB/s  4.035 bits/sample  3.965 ratio  31880064 B/op  41022 allocs/op
```

### Benchmark 名称与 CPU 后缀

`BenchmarkEEGCodecs/graph-rice/encode` 表示编码器和具体操作。

末尾的 `-12` 是 `GOMAXPROCS`，不是 EEG 通道数，也不表示编码器内部一定使用了
12 个工作线程。

### 迭代次数

名称后面的整数是 Go 实际执行的计时操作次数。一次操作的含义取决于子测试：

- `encode`：完整编码一次输入记录；
- 完整解码：完整解码所有通道一次；
- 范围解码：读取一个通道的一秒窗口一次。

### `ns/op`

每次操作耗费的纳秒数，越低越好。

对于范围读取，它近似表示一次 codec 查询延迟，但不包含磁盘 I/O、数据库索引、
网络传输和应用层复制。

### `MB/s`

每秒处理的未压缩信号字节数，越高越好。Go 根据 `ns/op` 和 benchmark 设置的
处理字节数计算：

```text
完整编码或解码字节数 = 通道数 × 每通道采样数 × 2
范围读取字节数       = 一秒窗口采样数 × 2
```

因此这里表示信号吞吐率，不是压缩文件的磁盘读写速度。

### `ratio`

无损压缩比：

```text
ratio = 未压缩字节数 / 压缩字节数
```

越高越好。例如 `3.965 ratio` 表示压缩 payload 大约是原始 INT16 信号的
`1 / 3.965 = 25.2%`。

该指标只统计 codec 返回的 payload，不包含数据库、SSTable、文件系统或网络的
外层封装开销。

### `bits/sample`

每个标量通道采样点平均占用的压缩位数：

```text
bits/sample = 压缩字节数 × 8 / 所有通道的总采样数
```

越低越好。原始 INT16 是 16 bits/sample，因此 `4.035 bits/sample` 对应的压缩比
约为 `16 / 4.035 = 3.97x`。

Graph Rice 的 bundle 元数据、分区头、父通道索引、预测系数和校验码都包含在这个
指标中，因为它们均属于实际保存的 codec payload。

### `B/op`

每次操作累计发生的堆内存分配字节数，越低通常意味着垃圾回收压力越小。

它表示累计分配量，不等于峰值常驻内存。一次操作可以重复申请和释放同一块内存，
因此 `B/op` 可能高于运行期间的最大实际占用。

### `allocs/op`

每次操作发生的堆内存分配次数。对于高并发和低延迟场景，减少分配次数通常有助于
降低垃圾回收开销和尾延迟。

### `samples/read`

每次范围读取返回的标量采样点数量，通常等于一秒的数据：

```text
samples/read = round(采样率)
```

如果整段记录不足一秒，则读取完整记录。这个字段用于确认不同数据集和采样率下每次
查询的实际工作量。

### `rmse`

原始信号和解码信号之间的均方根误差：

```text
RMSE = sqrt(sum((原始值 - 解码值)^2) / 采样数)
```

对于无损编码，结果必须为 0。非零结果表示数据损坏或 codec 实现存在错误；对于
有损编码，RMSE 用来衡量重建失真，越低越好，但必须结合信号量程和其他质量指标。

### `max-error`

全部采样点中最大的绝对重建误差。对于无损编码，该值必须为 0。

### `prd-percent`

百分比均方根差：

```text
PRD = 100 × sqrt(误差能量 / 原始信号能量)
```

该指标只在有损完整解码测试中报告，越低越好。它比绝对 RMSE 更方便比较幅值范围
不同的记录，但仍不能代替频带功率和下游任务质量评估。

质量指标只显示在完整解码行，因为该测试重建了整段记录。包中的 `EEGQuality`
还支持 PRD、SNR、相关系数和 EEG 频带功率误差，可供后续有损 codec benchmark
使用。

## 如何解读和比较结果

压缩是多目标权衡，不应只根据一个指标排名：

- 在线导入通常优先关注编码 `MB/s`、`B/op` 和延迟。
- 冷数据归档通常优先关注 `ratio` 或 `bits/sample`。
- 交互式波形浏览通常优先关注范围读取的 `ns/op` 和内存分配。
- 批量导出和分析通常优先关注完整解码 `MB/s`。
- 有损压缩还必须满足质量限制，不能只比较压缩比。

只有在数据集、机器、Go 版本、电源模式、`GOMAXPROCS` 和运行命令一致时，结果才
适合直接比较。建议：

1. 使用 `-benchtime=2s -count=5` 或更长时间运行。
2. 测试期间避免执行其他 CPU 密集任务。
3. 比较多次结果的中位数和波动，不只选最快的一次。
4. 使用多份 EEG 数据，覆盖不同导联、采样率、伪迹和临床状态。
5. 发布结果时同时记录原始数据说明、机器环境和完整 benchmark 命令。

## 当前范围与限制

- 输入目前只支持交错、小端序、无头 INT16 原始数据。
- 测试的是内存中的 codec 工作，不包含磁盘和网络 I/O。
- 当前不报告峰值内存；`B/op` 是累计堆分配量。
- 一秒范围测试读取最后一个通道，并在不同迭代中确定性地改变窗口起点。
- 内置数据是确定性的，但不具有临床代表性。
- DWT/DCT 的范围读取和 Gorilla 范围读取会完整解码通道，输出名称带 `full-scan`。
- Multi-channel FLAC 最多支持 8 个通道；输入通道更多时只测试前 8 个，并按这 8 个
  通道重新计算吞吐率和压缩比。
- 当前有损 benchmark 报告 RMSE、PRD 和最大误差；完整 EEG 频带质量评估仍应通过
  `EEGQuality` 在代表性数据集上单独执行。
