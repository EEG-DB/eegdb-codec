# eegdb-codec

本仓库提供 EEG 采样与事件的压缩、解压缩算法。Go 公共 API 在 `pkg/codec`，数据类型与算法号在 `pkg/wire`；`cmd/eegdb-codec` 构建只读解码 C ABI。本库处理传入的样本和字节，不管理数据库文件或网络连接。

This repository implements compression and decompression of EEG samples and events. The public Go API is in `pkg/codec`, and data types and algorithm identifiers are in `pkg/wire`. `cmd/eegdb-codec` builds a read-only C decoder ABI. The library operates on supplied samples and bytes. Database files and network connections are managed by its callers.

INT16 `smallest` 支持新的 AP16 归档帧类型 4 和 5。[格式说明](docs/ARCHITECTURE.md#ap16-archive)

INT16 `smallest` supports AP16 archive frame types 4 and 5. [Format details](docs/ARCHITECTURE.md#ap16-archive)

本项目采用 [PolyForm Noncommercial 1.0.0](LICENSE) 或[商业授权](COMMERCIAL_LICENSE.md)。`internal/codec/format/wavpack/` 的 WavPack 代码使用 BSD 3-Clause，许可文本在该目录。

This project is available under [PolyForm Noncommercial 1.0.0](LICENSE) or a separate [Commercial License](COMMERCIAL_LICENSE.md). The WavPack code under `internal/codec/format/wavpack/` uses the BSD 3-Clause license, whose text is included in that directory.

<a id="go-快速开始"></a>

## Go 快速开始 / Go Quick Start

需要 Go 1.25。为包含原生 WavPack 解码的构建准备 C 编译器并启用 CGO。在新项目目录中安装：

Go 1.25 is required. Install a C compiler and enable CGO for builds that include native WavPack decoding. Install the module from a new project directory.

```bash
go mod init example.com/eegdb-codec-demo
go get github.com/EEG-DB/eegdb-codec/pkg/codec
```

将以下代码保存为 `main.go`，运行 `CGO_ENABLED=1 go run .`，预期输出 `[1 -2 3]`。

Save the following code as `main.go` and run `CGO_ENABLED=1 go run .`. Expected output: `[1 -2 3]`.

```go
package main

import (
    "fmt"
    "log"

    "github.com/EEG-DB/eegdb-codec/pkg/codec"
)

func main() {
    samples := []int16{1, -2, 3}
    payload, algo, err := codec.EncodeInt16Samples(samples)
    if err != nil {
        log.Fatal(err)
    }
    decoded, err := codec.DecodeInt16Samples(payload, algo, len(samples))
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(decoded)
}
```

<a id="c-解码库"></a>

## C 解码库 / C Decoding Library

在仓库根目录、有 Make 和 C 编译器的环境中运行 `make codec-shared`。动态库输出到 `bin/`，Linux 为 `libeegdbcodec.so`，macOS 为 `libeegdbcodec.dylib`，Windows 为 `eegdbcodec.dll`。C 调用者包含 [api/eegdb_codec.h](api/eegdb_codec.h)，并保留同目录的 [generated_wire.h](api/generated_wire.h)。

Run `make codec-shared` from the repository root with Make and a C compiler installed. Shared libraries are written to `bin/`: `libeegdbcodec.so` on Linux, `libeegdbcodec.dylib` on macOS, and `eegdbcodec.dll` on Windows. C callers include [api/eegdb_codec.h](api/eegdb_codec.h) alongside [generated_wire.h](api/generated_wire.h).

<a id="架构设计"></a>

## 架构设计 / Architecture

```text
Go 调用方 / C ABI
  → pkg/codec（公共编码、解码 API）
    ├── internal/codec/strategy（编码候选与选择）
    ├── internal/codec/registry（按算法号路由解码）
    ├── internal/codec/signal（差分、Rice、Gorilla 等）
    ├── internal/codec/format（FLAC、WavPack）
    ├── internal/codec/block（LZ4、Zstd 外层压缩）
    ├── internal/codec/segment（分段和范围读取）
    ├── internal/codec/multichannel（通道组编码）
    └── internal/codec/lossy（量化和有损变换）
  → pkg/wire（数据类型、算法号、事件定义）
```

`pkg/wire` 是编码标识的来源；生成脚本将常量同步到 C。算法实现保留在 `internal/codec`，公共 Go API 不暴露内部包。详见 [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)。

`pkg/wire` defines encoding identifiers. Generation scripts synchronize constants to C. Algorithm implementations stay under `internal/codec`, and the public Go API exposes the supported interfaces. See [architecture](docs/ARCHITECTURE.md).

<a id="数据结构与格式"></a>

## 数据结构与格式 / Data structures and formats

编码产出 **payload + 算法号**，解码还需要数据类型和样本数。这些数据本身不是数据库或 `.edb` 文件。信号算法利用采样的时间相关性，部分结果再由 LZ4/Zstd 包裹；FLAC/WavPack 使用自己的格式路径。分段格式保留独立窗口，便于范围读取。多通道 bundle 包含通道描述与共享编码数据；显式共享 Huffman payload 保存模型及帧目录。格式分层见 [docs/LAYERS.md](docs/LAYERS.md)，共享 Huffman 格式见 [docs/SHARED_HUFFMAN.md](docs/SHARED_HUFFMAN.md)。

Encoding returns a **payload and algorithm identifier**. Decoding also requires the data type and sample count. Callers store these values in their database or file container. Signal algorithms exploit temporal correlation, and some payloads receive an outer LZ4/Zstd layer. FLAC and WavPack use their own format paths. Segmented formats keep independent windows for range reads. Multi-channel bundles contain channel descriptors and shared encoded data. Self-contained shared Huffman payloads include the model and frame directory. See [format layers](docs/LAYERS.md) and [shared Huffman](docs/SHARED_HUFFMAN.md).

<a id="代码流程"></a>

## 代码流程 / Code flow

1. **编码：** 调用 `pkg/codec` 类型化 API；`strategy` 根据样本和选项评估候选，必要时比较实际编码大小，返回 payload 与 `wire.Algo`。浮点、有损及多通道模式使用各自的候选路径。<br>**code:** calls `pkg/codec`-typeed API; `strategy` evaluates candidates based on samples and options, comparing the actual size of codes if necessary, returning to payload and `wire.Algo`.
2. **解码：** 调用方提供 payload、算法号、数据类型和样本数；`registry` 分派实现。若存在块压缩，先拆外层，再由信号或格式解码器还原样本。范围接口只返回请求区间。<br>**Decoding:** Caller provides payload, algorithm number, data type and sample numbers; `registry` assignments are made. If a block compression exists, the outer layer is removed and then the original sample is returned by signal or format decoder. The range interface returns only to the requested area.
3. **跨语言读取：** C ABI 将输入交给 `pkg/codec` 的只读解码路径，上层语言绑定可通过该 ABI 调用。<br>**Reads across languages:** C ABI will enter a read-only decoded path to `pkg/codec`, where the upper language binding can be called.

## 载荷与 ABI 契约 / Payload and ABI contract

持久化载荷时同时保存算法号、数据类型、样本数以及应用自己的格式版本。算法号由 `pkg/wire` 定义。调用 C 接口时，用 `EEGDBCodecVersion` 检查 ABI 版本，用 `EEGDBCodecPayloadVersion` 核对载荷版本（缺失该符号时拒绝压缩传输），用 `EEGDBCodecAlgoSupported` 检查数据类型与算法组合。未知格式或不支持的组合会返回错误。

Persist the algorithm identifier, data type, sample count and application format version with each payload. `pkg/wire` defines algorithm identifiers. C callers use `EEGDBCodecVersion` to check the ABI version, `EEGDBCodecPayloadVersion` to check the payload format before transfer (reject a missing symbol), and `EEGDBCodecAlgoSupported` to check type/algorithm combinations. Unknown formats and unsupported combinations return errors.

基准入口与输入格式见 [BENCHMARK.md](docs/BENCHMARK.md)，更多资料见 [文档索引](docs/README.md)。

See [BENCHMARK.md](docs/BENCHMARK.md) for benchmark entry points and input formats, and the [documentation index](docs/README.md) for other guides.

## 动态窗口建议 / Dynamic window recommendations

调用方按统一时间轴对每个数值通道调用 `MeasureSignalTile`，再用同一个 `WindowEvidence` 汇总当前时间片。每次 `Add` 返回通道自己的变化判断，`RecommendBoundary` 结合投票和累计字节估算建议公共边界。整数按相邻差值估算位宽，浮点按原始宽度计费。估值用于分块，最终压缩大小以实际编码为准。

Call `MeasureSignalTile` per numeric channel on a common timeline. Use one `WindowEvidence` per interval. Each `Add` returns a local change decision. `RecommendBoundary` combines channel votes and accumulated byte estimates. Integer cost uses a delta width estimate and floating-point cost uses raw width. Measure actual encoded payloads to compare compression sizes.

### 单通道载荷预估 / Scalar payload estimation

`family, size := codec.EstimateBalancedPCM(samples, sampleRate, segmentSeconds)` 在不编码的情况下返回 balanced 冷启动候选中预计字节数最小的算法族及其估值。输入为 INT16 或用 int32 保存的有符号 INT24。估值不含存储头、通道联合编码和历史校正。最终选择还会权衡速度，Delta 可能再套用 Zstd。该估值适合筛选候选，不能当作分配缓冲区的上限。

`codec.EstimateBalancedPCM` returns the family with the smallest predicted balanced cold-start payload and its byte estimate without encoding. Inputs are INT16 or signed INT24 stored in int32. The estimate excludes storage headers, bundles and calibration history. Speed preferences may change the final choice and Delta may use Zstd. Use this for screening candidates only. It is not a buffer size bound.

balanced 对至多 16,384 点的入围 Delta 候选细化分段位宽和字节对齐开销，按实际封装条件判断是否还需试压。Predictive Rice 估算分区头和商取整误差。对于明显平滑或交替的信号，LPC-Rice 最多抽取两段各 512 点，使用自相关和 Levinson–Durbin 递推估计预测残差。复测方法见[基准指南](docs/BENCHMARK.md)。

For admitted Delta candidates up to 16,384 samples, balanced refines segment widths and byte padding and checks wrapper eligibility before another trial. Predictive Rice accounts for partition headers and quotient rounding. For strongly smooth or alternating signals, LPC-Rice probes up to two runs of 512 samples each and estimates residual power using autocorrelation and Levinson–Durbin recursion. See the [benchmark guide](docs/BENCHMARK.md).
