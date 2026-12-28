# 验证局部解码

[文档目录](../../../README.md#文档目录) · [English](../../en/decode/README.md)

使用 `DecodeInt16SamplesRange(payload, algo, count, start, end)`。第三个参数传完整块的原始点数。以 7680 点为例。

| 区间 | 预期结果 |
| --- | --- |
| [0,7680) | 与完整解码相同 |
| [256,512) | 返回 256 点 |
| [512,512) | 空结果 |
| [512,7681) | 越界错误 |

LZ4 或 Zstd 外层可能需要完整展开。重复读取 SHF1 时复用[共享模型读取器](../formats/shared-huffman.md)。
