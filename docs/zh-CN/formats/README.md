# 载荷格式与算法号

[文档目录](../../../README.md#文档目录) · [English](../../en/formats/README.md)

## 如何读取一块信号

从外层记录取出数据类型、总样本数、算法和载荷。类型决定输出宽度。INT16、INT24、FLOAT32、FLOAT64、INT64 的类型号依次为 `0x01` 到 `0x05`。INT24 用 int32 承载。事件号为 `0xFF`。编码策略和实际算法是两个独立字段。

1. 信号编码根据类型利用差分、预测残差、浮点 XOR 或事件字典。原始值由 `AlgoNone` 标识。
2. 分段 Delta 以 `EDBS` 标记。每段保留自身首值与位宽，部分范围可只还原相交段。请求范围必须满足 `0 ≤ start ≤ end ≤ numSamples`，相同端点返回空结果。
3. LZ4 和 Zstd 可以包装内层载荷。前 1 字节是内层算法，后 4 字节为小端未压缩长度，偏移 5 起为压缩内容。声明长度最多 256 MiB，解码器还按类型和样本数检查上限。外层包装可能需要完整解压。
4. FLAC、WavPack、多通道包和共享模型各自定义布局。调用者根据算法选择入口。`SHR1` 依赖外部模型，详见[模型格式](shared-huffman.md)。

例如收到 `AlgoZstd`，先读 5 字节头并验证长度。解压后的内层若是 `AlgoDeltaBitPack`，再检查 `EDBS` 与通道位宽，按原始样本数和请求区间解码。

## C 解码契约

`EEGDBCodecVersion` 返回 ABI 2，`EEGDBCodecPayloadVersion` 返回载荷版本 1。C 接口面向数值样本。状态码 0 成功，1 参数错误，2 解码失败，3 输出缓冲不足，4 类型或算法不支持。缓冲不足时 `outputLen` 返回所需字节数。

## [算法表](../../../pkg/wire/algo.go)

| ID | 常量 | 用途 |
| --- | --- | --- |
| 0x00 | `AlgoNone` | 原始样本直存 |
| 0x01 | `AlgoDeltaBitPack` | 整数 PCM 差分和位打包 |
| 0x02 | `AlgoDeltaOfDeltaS8b` | INT64 二阶差分与 Simple8b |
| 0x03 | `AlgoGorillaXOR` | 浮点数 Gorilla 异或编码 |
| 0x04 | `AlgoRLE` | 事件字典与游程编码 |
| 0x05 | `AlgoFrameBitPack` | INT32 分帧位打包 |
| 0x10 | `AlgoLZ4` | 使用 LZ4 压缩内层载荷 |
| 0x11 | `AlgoZstd` | 使用 Zstd 压缩内层载荷 |
| 0x12 | `AlgoFLAC` | 单通道 FLAC |
| 0x13 | `AlgoWavPack` | 单通道 WavPack |
| 0x14 | `AlgoMultiChannelFLAC` | 多通道 FLAC 联合包（MCFB） |
| 0x15 | `AlgoDWTLossy` | 离散小波变换有损编码 |
| 0x16 | `AlgoDCTLossy` | 离散余弦变换有损编码 |
| 0x17 | `AlgoPredictiveRice` | 预测残差与 Rice 编码 |
| 0x18 | `AlgoMultiChannelRice` | 多通道联合 Rice 编码 |
| 0x19 | `AlgoGraphRice` | 按通道关系图进行 Rice 编码 |
| 0x1A | `AlgoUVQuantize` | 按微伏步长将浮点值量化为 INT16 或 INT24 |
| 0x1B | `AlgoAdaptivePCM` | 逐帧选择差分、Rice 或带例外值的位打包 |
| 0x1C | `AlgoLPCRice` | 分区线性预测与 Rice 残差编码 |
| 0x1D | `AlgoSharedHuffman` | 帧间共享 Huffman 模型，字典内置 |
| 0x1E | `AlgoSharedHuffmanRef` | 引用容器管理的 Huffman 模型 |
| 0x1F | `AlgoColumnar` | 离散值或独立重排的整数帧 |
| 0x20 | `AlgoRANS` | 预测 PCM，每个分块独立使用 rANS 概率分布 |

- [共享 Huffman 载荷](shared-huffman.md)
