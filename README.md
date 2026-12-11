# eegdb-codec

本仓库提供 EEG 采样与事件的压缩、解压缩算法。Go 公共 API 在 `pkg/codec`，数据类型与算法号在 `pkg/wire`；`cmd/eegdb-codec` 构建只读解码 C ABI。本库处理传入的样本和字节，不管理数据库文件或网络连接。

许可证：[Apache-2.0](LICENSE)。`internal/codec/format/wavpack/` 的 WavPack 代码使用 BSD 3-Clause，许可文本在该目录。

## Go 快速开始

需要 Go 1.25。为包含原生 WavPack 解码的构建准备 C 编译器并启用 CGO。在新项目目录中安装：

```bash
go mod init example.com/eegdb-codec-demo
go get github.com/eegdb/eegdb-codec/pkg/codec
```

将以下代码保存为 `main.go`，运行 `CGO_ENABLED=1 go run .`，预期输出 `[1 -2 3]`。

```go
package main

import (
    "fmt"
    "log"

    "github.com/eegdb/eegdb-codec/pkg/codec"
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

## C 解码库

在仓库根目录、有 Make 和 C 编译器的环境中运行 `make codec-shared`。动态库输出到 `bin/`，Linux 为 `libeegdbcodec.so`，macOS 为 `libeegdbcodec.dylib`，Windows 为 `eegdbcodec.dll`。C 调用者包含 [api/eegdb_codec.h](api/eegdb_codec.h)，并保留同目录的 [generated_wire.h](api/generated_wire.h)。

## 架构设计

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

## 数据结构与格式

编码产出 **payload + 算法号**，解码还需要数据类型和样本数。这些数据本身不是数据库或 `.edb` 文件。信号算法利用采样的时间相关性，部分结果再由 LZ4/Zstd 包裹；FLAC/WavPack 使用自己的格式路径。分段格式保留独立窗口，便于范围读取。多通道 bundle 包含通道描述与共享编码数据；显式共享 Huffman payload 保存模型及帧目录。格式分层见 [docs/LAYERS.md](docs/LAYERS.md)，共享 Huffman 格式见 [docs/SHARED_HUFFMAN.md](docs/SHARED_HUFFMAN.md)。

## 代码流程

1. **编码：** 调用 `pkg/codec` 类型化 API；`strategy` 根据样本和选项评估候选，必要时比较实际编码大小，返回 payload 与 `wire.Algo`。浮点、有损及多通道模式使用各自的候选路径。
2. **解码：** 调用方提供 payload、算法号、数据类型和样本数；`registry` 分派实现。若存在块压缩，先拆外层，再由信号或格式解码器还原样本。范围接口只返回请求区间。
3. **跨语言读取：** C ABI 将输入交给 `pkg/codec` 的只读解码路径，上层语言绑定可通过该 ABI 调用。

## 版本兼容

持久化载荷时同时保存算法号、数据类型、样本数以及应用自己的格式版本。算法号由 `pkg/wire` 定义。较旧版本的解码器可能不支持后来加入的算法号。调用 C 接口时，可用 `EEGDBCodecVersion` 检查 ABI 版本，用 `EEGDBCodecAlgoSupported` 检查数据类型与算法的组合。升级持久化系统时，用已保存的载荷验证新解码器；回退前也验证旧解码器能否读取新版本写出的数据。

基准入口与输入格式见 [BENCHMARK.md](docs/BENCHMARK.md)，更多资料见 [文档索引](docs/README.md)。
