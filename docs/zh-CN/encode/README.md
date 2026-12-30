# 编码一个信号块

[文档目录](../../../README.md#文档目录) · [English](../../en/encode/README.md)

保留原始采样顺序和有效范围。缺失一段时分块记录，避免把补零当作实际测量。

1. INT16 传 `[]int16`，INT24 用 `[]int32`，先检查符号和 24 位范围。
2. 需要明确策略时调用 `EncodeInt16SamplesWithCodec(samples, codec.BlockCodecBalanced, 256)`。最后一个参数是采样率。Delta+BitPack 根据信号自动选择分段边界。
3. 成功后将算法、原始点数和载荷一起提交。多通道编码要核对[通道顺序和描述符](../../../pkg/codec/bundle.go)。

[选择策略](../strategies/README.md) · [读回](../decode/README.md)
