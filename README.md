# eegdb-codec

本仓库提供 EEG 采样与事件的压缩、解压缩算法。Go 公共 API 在 `pkg/codec`，数据类型与算法号在 `pkg/wire`；`cmd/eegdb-codec` 构建只读解码 C ABI。本库处理传入的样本和字节，不管理数据库文件或网络连接。

This repository implements compression and decompression of EEG samples and events. The public Go API is in `pkg/codec`, and data types and algorithm identifiers are in `pkg/wire`. `cmd/eegdb-codec` builds a read-only C decoder ABI. The library operates on supplied samples and bytes. Database files and network connections are managed by its callers.

Codec has no responsibility for database directories, import lifecycle, identity permissions, annotation revisions or frozen dataset manifests. Storage owns those boundaries and passes typed samples and payload metadata to Codec.

INT16 `smallest` 支持 AP16 归档帧类型 4 和 5。[格式说明](docs/ARCHITECTURE.md#ap16-archive)

INT16 `smallest` supports AP16 archive frame types 4 and 5. [Format details](docs/ARCHITECTURE.md#ap16-archive)

本项目采用 [PolyForm Noncommercial 1.0.0](LICENSE) 或[商业授权](COMMERCIAL_LICENSE.md)。`internal/codec/format/wavpack/` 的 WavPack 代码使用 BSD 3-Clause，许可文本在该目录。

This project is available under [PolyForm Noncommercial 1.0.0](LICENSE) or a separate [Commercial License](COMMERCIAL_LICENSE.md). The WavPack code under `internal/codec/format/wavpack/` uses the BSD 3-Clause license, whose text is included in that directory.

<a id="go-快速开始"></a>

### 冻结信号 / Frozen signals

Storage 用现有无损 EDB 编码保存冻结副本，再通过读回样本和覆盖区间核对 `eegdb-signal-v1` 指纹。Storage 在冻结文件头与通道目录之间写入 32 字节指纹。该字段计入归档大小，Codec 的载荷和算法号保持不变。缺口和快照引用由 Storage 管理。跨组件验证见 [Storage 冻结往返测试](https://github.com/EEG-DB/eegdb-storage/blob/main/datasets_test.go)。

Storage verifies archived payloads by reconstructing typed samples and spans. The 32-byte signal ID in the Storage archive sits outside the codec payload. Codec retains the same lossless formats. The [end-to-end measurement](https://github.com/EEG-DB/eegdb-studio/blob/main/tests/bench_research.py) includes storage and client overhead.

## Go 快速开始 / Go Quick Start

需要 Go 1.25。为包含原生 WavPack 解码的构建准备 C 编译器并启用 CGO。在空目录执行下面的安装命令。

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

## 解码条件 / Decoder requirements

每个载荷需同时保留实际算法号、数据类型、样本数及载荷版本。`fast`、`balanced` 和 `smallest` 是选型策略，同一策略允许不同块选用不同算法。范围解码以原始块为坐标，使用半开区间 `[start,end)`。多通道载荷还需要通道顺序，引用外部模型的载荷需要模型字典。

C 解码器使用 `EEGDBCodecVersion()` 检查 ABI 2，使用 `EEGDBCodecPayloadVersion()` 检查载荷版本 1。先用 `EEGDBCodecAlgoSupported` 检查类型和算法，再调用 `EEGDBCodecDecode`。事件编解码使用 Go API。常规验证运行 `go test ./...`。

Store each payload with its actual algorithm, type, count and payload version. Fast, Balanced and Smallest are selection policies. Individual blocks may choose different algorithms. Range decoders use half-open offsets within the original block. Bundles require channel ordering and referenced models need a dictionary.

Check ABI 2 with `EEGDBCodecVersion()` and payload version 1 with `EEGDBCodecPayloadVersion()`. Verify the type and algorithm with `EEGDBCodecAlgoSupported` before calling `EEGDBCodecDecode`. Use Go for events. Run `go test ./...` for verification.

[文档 / Documentation](docs/README.md) · [格式 / Formats](docs/LAYERS.md) · [基准 / Benchmarks](docs/BENCHMARK.md)

## 动态窗口建议 / Dynamic window recommendations

调用方按统一时间轴对每个数值通道调用 `MeasureSignalTile`，再用同一个 `WindowEvidence` 汇总当前时间片。每次 `Add` 返回通道自己的变化判断，`RecommendBoundary` 结合投票和累计字节估算建议公共边界。整数按相邻差值估算位宽，浮点按原始宽度计费。估值用于分块，最终压缩大小以实际编码为准。

Call `MeasureSignalTile` per numeric channel on a common timeline. Use one `WindowEvidence` per interval. Each `Add` returns a local change decision. `RecommendBoundary` combines channel votes and accumulated byte estimates. Integer cost uses a delta width estimate and floating-point cost uses raw width. Measure actual encoded payloads to compare compression sizes.

### 单通道载荷预估 / Scalar payload estimation

`family, size := codec.EstimateBalancedPCM(samples, sampleRate, segmentSeconds)` 在不编码的情况下返回 balanced 冷启动候选中预计字节数最小的算法族及其估值。输入为 INT16 或用 int32 保存的有符号 INT24。估值不含存储头、通道联合编码和历史校正。最终选择还会权衡速度，Delta 可能再套用 Zstd。该估值适合筛选候选，不能当作分配缓冲区的上限。

`codec.EstimateBalancedPCM` returns the family with the smallest predicted balanced cold-start payload and its byte estimate without encoding. Inputs are INT16 or signed INT24 stored in int32. The estimate excludes storage headers, bundles and calibration history. Speed preferences may change the final choice and Delta may use Zstd. Use this for screening candidates only. It is not a buffer size bound.

balanced 对至多 16,384 点的入围 Delta 候选细化分段位宽和字节对齐开销，按实际封装条件判断是否还需试压。Predictive Rice 估算分区头和商取整误差。对于明显平滑或交替的信号，LPC-Rice 最多抽取两段各 512 点，使用自相关和 Levinson–Durbin 递推估计预测残差。复测方法见[基准指南](docs/BENCHMARK.md)。

For admitted Delta candidates up to 16,384 samples, balanced refines segment widths and byte padding and checks wrapper eligibility before another trial. Predictive Rice accounts for partition headers and quotient rounding. For strongly smooth or alternating signals, LPC-Rice probes up to two runs of 512 samples each and estimates residual power using autocorrelation and Levinson–Durbin recursion. See the [benchmark guide](docs/BENCHMARK.md).
