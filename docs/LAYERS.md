# 载荷格式与算法号 / Payloads and algorithm IDs

## 如何读取一块信号

从外层记录取出数据类型、总样本数、算法和载荷。类型决定输出宽度。INT16、INT24、FLOAT32、FLOAT64、INT64 的类型号依次为 `0x01` 到 `0x05`。INT24 用 int32 承载。事件号为 `0xFF`。编码策略和实际算法是两个独立字段。

1. 信号编码根据类型利用差分、预测残差、浮点 XOR 或事件字典。原始值由 `AlgoNone` 标识。
2. 分段 Delta 以 `EDBS` 标记。每段保留自身首值与位宽，部分范围可只还原相交段。请求范围必须满足 `0 ≤ start ≤ end ≤ numSamples`，相同端点返回空结果。
3. LZ4 和 Zstd 可以包装内层载荷。前 1 字节是内层算法，后 4 字节为小端未压缩长度，偏移 5 起为压缩内容。声明长度最多 256 MiB，解码器还按类型和样本数检查上限。外层包装可能需要完整解压。
4. FLAC、WavPack、多通道包和共享模型各自定义布局。调用者根据算法选择入口。`SHR1` 依赖外部模型，详见[模型格式](SHARED_HUFFMAN.md)。

例如收到 `AlgoZstd`，先读 5 字节头并验证长度。解压后的内层若是 `AlgoDeltaBitPack`，再检查 `EDBS` 与通道位宽，按原始样本数和请求区间解码。

## C 解码契约

`EEGDBCodecVersion` 返回 ABI 2，`EEGDBCodecPayloadVersion` 返回载荷版本 1。C 接口面向数值样本。状态码 0 成功，1 参数错误，2 解码失败，3 输出缓冲不足，4 类型或算法不支持。缓冲不足时 `outputLen` 返回所需字节数。

## [算法表 / Algorithm table](../pkg/wire/algo.go)

| ID | 常量 / Symbol | 用途 / Purpose |
| --- | --- | --- |
| 0x00 | `AlgoNone` | uncompressed passthrough |
| 0x01 | `AlgoDeltaBitPack` | delta + bitpack for PCM-like integer signals |
| 0x02 | `AlgoDeltaOfDeltaS8b` | delta-of-delta + Simple8b for int64 sequences |
| 0x03 | `AlgoGorillaXOR` | Gorilla-style XOR compression for floats |
| 0x04 | `AlgoRLE` | dictionary/RLE event encoding |
| 0x05 | `AlgoFrameBitPack` | frame bitpack for int32 |
| 0x10 | `AlgoLZ4` | block wrapper: LZ4 around an inner signal payload |
| 0x11 | `AlgoZstd` | block wrapper: Zstd around an inner signal payload |
| 0x12 | `AlgoFLAC` | single-channel FLAC PCM |
| 0x13 | `AlgoWavPack` | single-channel WavPack PCM |
| 0x14 | `AlgoMultiChannelFLAC` | multi-channel FLAC bundle (MCFB) |
| 0x15 | `AlgoDWTLossy` | DWT lossy transform codec |
| 0x16 | `AlgoDCTLossy` | DCT lossy transform codec |
| 0x17 | `AlgoPredictiveRice` | predictive residual + Rice coding |
| 0x18 | `AlgoMultiChannelRice` | multi-channel Rice bundle |
| 0x19 | `AlgoGraphRice` | graph-structured channel Rice coding |
| 0x1A | `AlgoUVQuantize` | float quantization to uV-step int16/int24 PCM |
| 0x1B | `AlgoAdaptivePCM` | frame-adaptive delta/Rice/patched-bitpack PCM |
| 0x1C | `AlgoLPCRice` | partitioned linear prediction + Rice residuals |
| 0x1D | `AlgoSharedHuffman` | self-contained framed PCM with a shared Huffman model |
| 0x1E | `AlgoSharedHuffmanRef` | framed PCM referencing a container-managed Huffman model |
| 0x1F | `AlgoColumnar` | discrete or independently shuffled integer frames |
| 0x20 | `AlgoRANS` | predictive PCM with a per-chunk rANS distribution |

## English

Read the persisted type, original count, algorithm and payload. Type codes 1 through 5 represent INT16, INT24, FLOAT32, FLOAT64 and INT64. INT24 occupies int32 in memory. Events use 0xFF. The algorithm identifies the actual representation selected by the encoder.

Signal coding uses differences, residuals, floating-point XOR or an event dictionary. Segmented Delta uses EDBS with independent starts and bit widths. Half-open ranges must fit the original count. Equal endpoints yield an empty result.

For LZ4 or Zstd, read the inner algorithm byte, a little-endian uint32 uncompressed length and the compressed body at offset 5. Validate the declared size against 256 MiB and type-specific count limits. A range request may require full outer decompression. For an inner Delta payload, inspect EDBS and the channel width before reconstructing the requested samples. FLAC, WavPack, bundles and shared-model payloads have dedicated layouts. SHR1 requires its enclosing dictionary.

The numeric C decoder exposes ABI 2 and payload version 1. Status 0 means success, 1 invalid argument, 2 decode failure, 3 insufficient capacity and 4 unsupported pair. On status 3, `outputLen` reports required bytes.
