# 编码选择与包职责

[文档目录](../../../README.md#文档目录) · [English](../../en/algorithms/README.md)

[公共 API](../../../pkg/codec) 接收类型化样本，返回字节和实际算法。调用者管理采样网格、块边界和容器索引。[wire](../../../pkg/wire) 定义类型、算法号与事件。编码器的选择依据和解码器所需的信息分离，读取无需重跑选型。

## 选择策略

- `fast`、`balanced`、`smallest` 分别侧重编码耗时、综合成本和载荷大小。具体可选算法受类型、块长度和信号统计约束。`EstimateBalancedPCM` 估算整数块的候选家族和字节数，结果可用于规划，写入时记录实际返回值。
- 连续块可在同一流内复用 `AdaptiveSelector`，用稳定的通道键区分状态。联合编码需保存通道排列，比较时计入目录和引用开销。相关性不足时独立编码也可能更小。
- `MeasureSignalTile` 支持整数与浮点通道。调用方把同一时间片的证据汇入 `WindowEvidence`，由存储层决定物理块切点。分段、物理块和传输批次可以有不同长度。

<a id="ap16-archive"></a>

## INT16 归档

`smallest` 对至少 256 点的输入比较 AP16 与单通道候选。AP16 以最多 2048 点的独立帧保存，外层算法为 `AlgoAdaptivePCM`。类型 4 使用两级可逆整数 CDF 5/3 提升和对称边界，最粗低频带做差分。类型 5 对一阶差分使用四抽头归一化 LMS，基于重建样本更新 Q14 权重。预测状态在帧边界重置。

## 有损编码与重建误差

[有损接口](../../../pkg/codec/lossy_codec.go) 显式选择 DWT、DCT 或浮点电压量化等策略，参数包括分解层数、阈值、保留比例或量化步长。评估时先核对长度、采样率和单位。`EEGQuality` 对原始值和重建值计算 RMSE、PRD、信噪比、相关系数、最大绝对误差和频段功率误差。它比较两组数据的共同长度。Studio 的质检处理原始通道并生成可复核标记，两者用途不同。

## 整数信号与残差

- Columnar 模式 4 为稀疏 ADC 电平建立有序字典，最多 4096 个电平、跨度不超过 65535。序号使用预测 Rice 编码。
- ERCE v3 以参数 63 表示稀疏分区，交替记录零游程及非零残差。`AlgoRANS` 在块内使用静态模型，每 2048 点重置。
- GRRB v2 支持两个参考通道，解码时需保留依赖顺序。Delta BitPack 可以提取差分共有的低位零，同时保留初值和移位信息。
- amd64 上的部分差分统计、打包和 Rice 操作支持 AVX2。`-tags purego` 可用于核对纯 Go 实现。

```text
pkg/codec → internal/codec/strategy → signal, segment, multichannel, block, format
pkg/codec → internal/codec/registry → typed decoders
cmd/eegdb-codec → pkg/codec.DecodeRaw
```

[算法号](../formats/README.md) · [调用路径](../internals/README.md)
