# EEGDB Codec

[English](README.en.md) · [快速开始](#快速开始) · [文档目录](#文档目录)

**EEGDB Codec 是面向脑电、脑磁及多通道生理信号的编解码库。** 将一段类型明确的样本编码为字节，保存实际算法号，再完整解码或读取指定采样区间。可以独立集成到采集工具和自定义容器，也可以通过 EEGDB Storage 使用。

[Go 接口](pkg/codec) · [C 解码器](api/eegdb_codec.h) · [算法号](docs/zh-CN/formats/README.md) · [性能基准](docs/zh-CN/benchmarks/README.md)

## 为什么按信号类型压缩

一段平稳的脑电信号中，两个连续采样值可能很接近。保留起点，再用少量位记录变化，往往比逐个保存原始整数更紧凑。遇到突变、平线或噪声时，同样的编码可能失去优势。

例如，`[1000, 1002, 1001, 1003]` 可表示为起点 `1000` 和差分 `[2, -1, 2]`。真实载荷还需保存分段信息等开销。短块可能直接保留原始值。

## 核心能力

- 按信号类型选择差分、预测残差、浮点 XOR 等表示。
- 对单个块选择编码，或为连续流保留按通道区分的历史信息。
- 对相关通道尝试联合编码，比较包含通道描述符的总载荷。
- 按原始样本索引解码局部范围，按需使用外部共享模型。
- 在 Go 中读写样本和事件，在 C 中解码受支持的数值载荷。

## 输入类型

| 输入 | 类型号 | 内存表示 | 注意事项 |
| --- | --- | --- | --- |
| INT16 | 0x01 | int16 | 16 位有符号数字量 |
| INT24 | 0x02 | int32 | 有效范围 −8388608 到 8388607 |
| FLOAT32 | 0x03 | float32 | 保留单精度输入 |
| FLOAT64 | 0x04 | float64 | 保留双精度输入 |
| INT64 | 0x05 | int64 | 适合整数序列 |
| 事件 | 0xFF | Go | 单独使用事件接口 |

## 编解码架构

```mermaid
flowchart LR
    A[Typed samples] --> S[Candidate selection]
    S --> P[Payload]
    S --> I[Algorithm ID]
    P --> B[Caller block index]
    I --> B
    M[Type and sample count] --> B
    B --> D[Decoder dispatch]
    D --> F[Full block]
    D --> R[Sample range]
```

调用方定义通道、时间轴和块边界，并建立文件索引。Codec 处理传入的样本与载荷。如果目标是管理整晚记录、采集缺口和标注，使用 [EEGDB Storage](https://github.com/EEG-DB/eegdb-storage)。

## 压缩算法

| 编码方式 | 如何表示数据 |
| --- | --- |
| Delta + BitPack | 记录首值与分段差分位宽 |
| Predictive Rice / LPC Rice | 根据历史样本预测当前值，编码残差 |
| Gorilla XOR | 利用相邻浮点位模式的相同部分 |
| FLAC / WavPack | 对整数 PCM 使用波形编码 |
| LZ4 / Zstd | 包裹内层载荷，保存内层算法和长度 |
| Shared Huffman | 多帧共用一套符号模型 |

<a id="ap16-archive"></a>

### INT16 归档

对于至少 256 个样本的 INT16 块，`smallest` 可以比较 AP16 帧。类型 4 使用可逆整数小波提升，类型 5 在一阶差分上使用自适应预测。每帧重置预测状态。详见[编码选择与帧类型](docs/zh-CN/algorithms/README.md)。

### 无损验证与有损实验

无损往返应逐点核对原始样本。显式有损接口提供 DWT、DCT 和电压量化。评估重建误差前核对长度、采样率与单位，再比较 RMSE、最大绝对误差及频带功率变化。

## 如何选择策略

| 策略 | 目标 | 建议先测量 |
| --- | --- | --- |
| fast | 优先编码速度 | 连续输入时的处理时间 |
| balanced | 平衡大小与时间 | 典型记录的字节数和读写成本 |
| smallest | 搜索更小的载荷 | 归档大小和额外计算成本 |

策略决定如何选，算法号记录实际选择。同一策略可以为两个块返回不同算法。解码时传入每块自己的算法号，无需重放选型过程。

## 单通道与联合编码

单通道块便于单独调度。比较多通道方案时，先将每条通道独立编码得到基线，再计算联合包及其描述符的大小。若主要查询一条导联，还要测量提取单个通道的耗时。

## 动态窗口

在公共时间轴上按通道调用 `MeasureSignalTile`，用 `WindowEvidence` 汇总变化与预计字节数。`RecommendBoundary` 提供分块建议，实际切点由调用方决定。[策略与窗口](docs/zh-CN/strategies/README.md)介绍如何验证估值。

## 共享模型

`SHF1` 自带字典，适合单独传递。`SHR1` 引用容器保存的模型，适合多个块共享。复制引用块时同时复制模型及其 ID。比较体积时把字典成本计入总量。[格式与示例](docs/zh-CN/formats/shared-huffman.md)

<a id="go-快速开始"></a>

## 快速开始

准备 Go 1.25 和支持 CGO 的 C 编译器。在空目录创建示例项目。

```bash
go mod init example.com/eegdb-codec-demo
go get github.com/EEG-DB/eegdb-codec/pkg/codec
```

将以下程序保存为 `main.go`，运行 `CGO_ENABLED=1 go run .`。

<!-- run -->
```go
package main

import (
    "fmt"
    "log"
    "slices"

    "github.com/EEG-DB/eegdb-codec/pkg/codec"
)

func main() {
    samples := []int16{1, -2, 3}
    payload, algo, err := codec.EncodeInt16Samples(samples)
    if err != nil {
        log.Fatal(err)
    }
    decoded, err := codec.DecodeInt16Samples(payload, algo, len(samples))
    if err != nil || !slices.Equal(decoded, samples) {
        log.Fatalf("round trip failed: %v", err)
    }
    fmt.Println(decoded)
}
```

预期输出 `[1 -2 3]`。实际保存时还需记录[块元数据](docs/zh-CN/concepts/README.md)。

## 范围解码与性能测量

用下例替换 `main.go`。生成 30 秒、256 Hz 的周期斜坡，分别编码，再按 `[256,512)` 读取第二秒。原始输入为 7,680 个 INT16，共 15,360 字节。

<!-- run -->
```go
package main

import (
    "fmt"
    "log"
    "slices"

    "github.com/EEG-DB/eegdb-codec/pkg/codec"
)

func main() {
    samples := make([]int16, 30*256)
    for j := range samples {
        samples[j] = int16(j%256 - 128)
    }
    for _, policy := range []codec.BlockCodec{
        codec.BlockCodecFast,
        codec.BlockCodecBalanced,
        codec.BlockCodecSmallest,
    } {
        data, id, err := codec.EncodeInt16SamplesWithCodec(samples, policy, 256, 1)
        if err != nil {
            log.Fatal(err)
        }
        part, err := codec.DecodeInt16SamplesRange(data, id, len(samples), 256, 512)
        if err != nil || !slices.Equal(part, samples[256:512]) {
            log.Fatalf("range mismatch: %v", err)
        }
        fmt.Printf("%s algo=%d bytes=%d range=%d\n", policy, id, len(data), len(part))
    }
}
```

每行应显示 `range=256`。将 15,360 除以 `bytes` 即为该输入的载荷压缩倍率。周期斜坡便于验证偏移，评估实际压缩率请使用自己的连续记录。

### 合成信号测量

下表使用仓库的 `eeg-int16` 基准输入，与上面的斜坡示例不同。每块 8,192 点，512 Hz，原始大小 16,384 字节。局部解码只返回 512 点。

| 策略 | 载荷字节 | 算法号 | 编码 μs | 完整解码 μs | 读取一秒 μs |
| --- | ---: | ---: | ---: | ---: | ---: |
| fast | 9,320 | 0x01 | 21.181 | 15.751 | 1.534 |
| balanced | 5,415 | 0x1C | 380.123 | 71.039 | 12.913 |
| smallest | 5,415 | 0x1C | 521.600 | 72.721 | 12.453 |

在这块信号上，`balanced` 和 `smallest` 都选了 LPC Rice。扩大候选搜索增加了编码时间，载荷大小相同。换成噪声或突变输入，选择也会改变。

测试环境为 Linux amd64、AMD Ryzen 5 9600X、Go 1.25.0，源码 `6a3eeb2`。耗时为五轮中位数，使用一个 Go 逻辑处理器。

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkCodec$/^eeg-int16$/^(fast|balanced|smallest)$' -benchtime=100ms -count=5 -cpu=1
```

### 复现基准

从仓库根目录运行一次正确性检查。正式比较时使用[重复测量与真实输入](docs/zh-CN/benchmarks/README.md)。

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkCodec' -benchtime=1x -cpu=1
```

分别报告编码、完整解码、局部解码和堆分配。载荷大小不含 EDB 索引、SQLite、网络帧和源文件头。

<a id="c-解码库"></a>

## Go 接口选择

| 任务 | 入口 | 调用时保留 |
| --- | --- | --- |
| 单块整数编码 | `EncodeInt16SamplesWithCodec` | 采样率、分段秒数与策略 |
| 连续编码 | `NewAdaptiveSelector` | 稳定的通道键 |
| 范围读取 | `DecodeInt16SamplesRange` | 原始点数和块内边界 |
| 多次读取 SHF1 | `NewSharedHuffmanReader` | 经验证的模型与帧目录 |
| 有损效果评估 | `EEGQuality` | 对齐且单位相同的原始值和重建值 |

[接口与源码](docs/zh-CN/reference/go.md) · [实际调用路径](docs/zh-CN/internals/README.md)

## C 解码接口

在仓库根目录运行 `make codec-shared`。动态库写入 `bin/`，调用方需要同时保留 [eegdb_codec.h](api/eegdb_codec.h) 和 [generated_wire.h](api/generated_wire.h)。

1. 检查 `EEGDBCodecVersion()` 为 2，`EEGDBCodecPayloadVersion()` 为 1。
2. 用 `EEGDBCodecAlgoSupported` 检查类型和算法组合。
3. 调用 `EEGDBCodecDecode`。状态 3 时按 `outputLen` 指示的字节数准备缓冲区再试。

## 格式兼容性

持久化时分开记录接口版本、载荷版本、样本类型、样本数、实际算法与载荷边界。升级前用旧载荷核对完整解码、局部范围和错误处理。参见[算法表](docs/zh-CN/formats/README.md)。
### 把压缩块写入自己的文件

对每个独立块保存以下逻辑信息。具体字节布局由你的文件格式决定。

```text
channel_id, start_index, sample_count
data_type, payload_version, algorithm_id
payload_offset, payload_length
```

1. 根据通道和样本范围找到相交块，核对文件边界与载荷长度。
2. 从全局索引减去块起点，在原始块范围内解码。跨块时分别计算每块的区间。
3. 恢复全局位置，保留缺口。联合包和模型引用还需要前文的附加信息。

[跨块读取示例](docs/zh-CN/tutorials/README.md) · [解码边界](docs/zh-CN/decode/README.md)

## 文档目录

| 章节 | 在这里可以做什么 |
| --- | --- |
| [快速入门](docs/zh-CN/get-started/README.md) | 安装并验证首次往返 |
| [核心概念](docs/zh-CN/concepts/README.md) | 区分原始样本、载荷和外层容器 |
| [编码](docs/zh-CN/encode/README.md) | 准备单通道和多通道输入 |
| [解码](docs/zh-CN/decode/README.md) | 完整解码或读取局部范围 |
| [压缩算法](docs/zh-CN/algorithms/README.md) | 了解预测、残差、联合编码与模型 |
| [策略与窗口](docs/zh-CN/strategies/README.md) | 选择策略、预估大小和分块 |
| [载荷格式](docs/zh-CN/formats/README.md) | 查阅算法号和二进制布局 |
| [接口参考](docs/zh-CN/reference/README.md) | 查找 Go 入口和 C ABI |
| [集成教程](docs/zh-CN/tutorials/README.md) | 设计可独立读回的块索引 |
| [实现原理](docs/zh-CN/internals/README.md) | 追踪分派与验证路径 |
| [性能基准](docs/zh-CN/benchmarks/README.md) | 复现压缩、范围读取和选型实验 |

## EEGDB 生态

| 组件 | 用途 |
| --- | --- |
| [Codec](https://github.com/EEG-DB/eegdb-codec) | 编码与解码信号块 |
| [Storage](https://github.com/EEG-DB/eegdb-storage) | 在应用进程中打开本地数据库 |
| [Server](https://github.com/EEG-DB/eeg-db) | 通过网络共享多个数据库 |
| [Studio](https://github.com/EEG-DB/eegdb-studio) | 导入文件、浏览波形和标注 |

## 开发与测试

```bash
go test ./...
make codec-shared
python3 scripts/check_docs.py --examples
```

[调用路径](docs/zh-CN/internals/README.md) · [格式兼容性](docs/zh-CN/formats/README.md)

[文档维护与旧路径](docs/zh-CN/contributing.md)

## 授权协议

[PolyForm Noncommercial 1.0.0](LICENSE) · [商业授权](COMMERCIAL_LICENSE.md)

内置 WavPack 代码遵循 [BSD 3-Clause](internal/codec/format/wavpack/license.txt)。
