# 编解码基准与复现

[文档目录](../../../README.md#文档目录) · [English](../../en/benchmarks/README.md)

基准通过 `pkg/codec` 测量无损编码、完整解码、区间解码、自适应流式选择和多通道编码。结果仅包含 codec payload，不包含 EDF 头、注释、SSTable 索引、数据库元数据或网络协议。包内 `*_test.go` 的微基准用于定位算法热点；`test/bench` 是统一的对比入口。

## 运行

需要 Go、CGO C 编译器和 Python 3.10+；报告脚本只使用 Python 标准库。从仓库根目录运行：

```bash
# Smoke check, not a performance study
go test ./test/bench -run '^$' -bench '^BenchmarkCodec' -benchtime=1x -cpu=1

# Repeated synthetic measurements with reports
python3 scripts/benchmark.py --output /tmp/codec-run --count 5 --benchtime 500ms

# Complete real EDF/BDF recordings
python3 scripts/benchmark.py --input /data/recording.edf --output /tmp/codec-edf --count 5
python3 scripts/benchmark.py --edf-dir /data/recordings --output /tmp/codec-datasets --count 3

# Filter types, modes or operations
python3 scripts/benchmark.py --output /tmp/codec-meg \
  --filter '^BenchmarkCodec/meg-.*float64/(balanced|smallest)/decode' --count 5
```

输出目录必须是新目录。输入不存在、数据解析失败、回读不相等、没有匹配的测量结果或子进程失败，运行均返回非零状态。单独运行 Go 基准时可用 `EEGDB_BENCH_INPUT=/data/recording.edf` 指定输入。

## 场景与计时边界

| 入口 | 测量内容 |
| --- | --- |
| `BenchmarkCodec` | 单通道完整编码、完整解码、一秒区间解码。整数支持 LZ4、Zstd、FLAC、WavPack、fast、balanced、smallest 和 shared-huffman；浮点使用适用的无损模式。 |
| `BenchmarkCodecStream` | 整数通道按一秒输入块编码；每次迭代创建新 selector，在同一条流内部复用状态。 |
| `BenchmarkCodecBundle` | 四个相关 INT16 合成通道，比较 Graph Rice、MC Rice 和多通道 FLAC；测量编码、全通道解码和单通道一秒读取。 |

合成输入固定为 512 Hz、每通道 8,192 点，覆盖平滑 EEG、噪声、INT24 大幅瞬态、Float32 EEG，以及以 T/T/m 数值尺度生成的 Float64 MEG。它们是可重复的程序测试数据，不是临床记录。真实输入按通道保留原始有符号 16/24 位样本及各自采样率，排除注释通道，不进行物理校准或量化；混合采样率无需对齐。真实文件不会触发合成 bundle 测试。

数据生成、文件解析、完整回读比较和边界区间校验均不计时。浮点按位比较。计时中的解码调用包含该公共 API 自身的解析与校验成本；不预先安装隐藏的解析缓存。一秒范围不足时取全部样本，查询位置按固定序列变化。共享 Huffman 的大小包含模型、目录和 CRC；超过其载荷/帧上限的输入明确跳过该候选，其余算法继续测量。

## 指标

| 指标 | 定义 |
| --- | --- |
| `ns/op`, `MB/s` | 每次操作耗时，以及本次操作处理的未压缩逻辑字节吞吐；区间解码仅计算返回的样本。 |
| `raw-B` | INT16/INT24/Float32/Float64 分别按 2/3/4/8 字节计算，INT24 不按 Go 的 int32 内存宽度计算。 |
| `payload-B`, `payload/raw` | 实际压缩载荷字节和载荷/原始字节比；比值越小越好，可能大于 1。 |
| `algo-id` | 单通道编码最终选中的 wire 算法号；模式名不代表最终算法。 |
| `chunks/op`, `reused-chunks` | 流式编码的一次完整序列中块数与复用决策数。 |
| `B/op`, `allocs/op` | 计时区间内 Go 堆分配；不包含原生 C 分配或进程 RSS。 |

## 报告与比较

`metadata.json` 保存输入 SHA-256、代码提交和工作区状态、Go/系统/CPU 信息、依赖模块、命令及计时参数。每个输入保留原始 `.log` 和 Go JSON 事件。`results.csv`/`results.json` 保存每次测量，`summary.csv` 按“输入 + benchmark”给出重复测量的最小值、中位数、最大值，不跨记录平均压缩率。

`--count` 是同一 Go 测试进程内的重复测量；它不是独立进程试验，也不生成逐请求 P95/P99。比较版本时使用相同输入、硬件、CPU 数、参数和缓存条件，保留每次报告。使用 `GOWORK=off` 可验证固定依赖；使用 workspace 时报告同时记录本地主模块的提交状态。无损和有损结果不可混排；本套件只比较无损路径。

## 压缩预估准确性

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkEstimateAccuracy$' -benchtime=1x -cpu=1
python3 scripts/estimate_accuracy.py --edf-dir ../open-data --output /tmp/codec-accuracy \
  --jobs 4 --validation 'S005|chb01|SC400'
```

脚本递归读取 EDF/BDF。每个整数通道按 1、10、30 秒分别取开头、中间和结尾的完整窗口，同长度相同起点去重。窗口可以重叠。每窗独立运行 balanced 冷启动选择，Delta 自动分段。对通过生产预筛的每个候选实际编码并逐样本验证。最小值仅限这个候选集，排除跨通道、存储格式和历史复用。Delta 的实际字节包含可能使用的外层压缩。

`--validation` 用正则匹配相对路径，只标注分组，不训练参数。用受试者标识划分，避免同一人的记录跨组。新输出目录包含输入散列、日志、每窗 JSONL、按数据集、目录、文件、时长和分组汇总的 `summary.csv`，以及按候选算法汇总的 `families.csv`。开头的 `BenchmarkEstimateAccuracy` 命令使用合成数据，整体耗时包含所有候选编码和校验。

| 指标 | 定义 |
| --- | --- |
| WAPE / bias / P95 | 汇总表针对预计字节最少的候选，算法表针对该算法所有入围窗口。绝对误差之和或有符号误差之和除以实际字节之和，P95 为单窗绝对相对误差第 95 百分位。 |
| Top-1 / Top-2 | 按预估字节稳定排序，前一或前两个候选中有任一达到实测最小值即命中。 |
| first_loss / selected_loss | 预估第一或实际策略选中的载荷总大小相对候选最小载荷总和的增幅。 |
| extra_attempts / no_gain | 首选之后的实际尝试次数及其中未刷新最小字节数的次数，包含原始数据回退。 |
| plan_time_pct | 特征和计划构建耗时占其与实际选择编码耗时之和的比例，排除事后穷举和校验。 |

## 预估开销与多通道误差

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkScalarEstimate$' -benchmem -cpu=1
EEGDB_BENCH_INPUT=/path/to/recording.edf go test ./test/bench -run '^$' -bench '^BenchmarkBundleEstimate$' -benchtime=15x -cpu=1
```

单通道测试计时整个 PCM 输入的 balanced 预估。多通道测试按数字样本类型、采样率和样本数分组，在记录中央截取放得下的 1、10、30 秒窗口。每组至少需要两个通道。计时只包含复用已有单通道统计量后的联合预估。试编码和逐通道无损解码校验在计时区间外完成。

`mc-est-B`、`graph-est-B` 是筛选前的预估字节数，`mc-B`、`graph-B` 是实测值，均包含联合编码的通道描述符。`separate-B` 是独立编码的 payload 总和。按算法计算 WAPE 时，用绝对字节误差之和除以实测字节数之和。预估胜出不代表存储层一定会采用该编码。

## 与存储测量的关系

统计编码结果时同时保留输入类型、点数、策略、实际算法和载荷字节数。存储层的块目录、模型字典、文件索引和 SQLite 开销只能通过完整数据库测量。网络与 Studio 分析耗时单独记录。
