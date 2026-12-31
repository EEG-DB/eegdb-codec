# 策略与窗口

[文档目录](../../../README.md#文档目录) · [English](../../en/strategies/README.md)

调用方按统一时间轴对每个数值通道调用 `MeasureSignalTile`，再用同一个 `WindowEvidence` 汇总当前时间片。每次 `Add` 返回通道自己的变化判断，`RecommendBoundary` 结合投票和累计字节估算建议公共边界。整数按相邻差值估算位宽，浮点按原始宽度计费。估值用于分块，最终压缩大小以实际编码为准。

`family, size := codec.EstimateBalancedPCM(samples, sampleRate)` 在不编码的情况下返回 balanced 冷启动候选中预计字节数最小的算法族及其估值。输入为 INT16 或用 int32 保存的有符号 INT24。估值不含存储头、通道联合编码和历史校正。最终选择还会权衡速度，Delta 可能再套用 Zstd。该估值适合筛选候选，不能当作分配缓冲区的上限。

balanced 对至多 16,384 点的入围 Delta 候选细化分段位宽和字节对齐开销，按实际封装条件判断是否还需试压。Predictive Rice 估算分区头和商取整误差。对于明显平滑或交替的信号，LPC-Rice 最多抽取两段各 512 点，使用自相关和 Levinson–Durbin 递推估计预测残差。复测方法见[基准指南](../benchmarks/README.md)。

自适应选择器在排名编码连续两次比标量候选节省至少约 25% 后，最多连续 7 次跳过标量试编码。信号特征发生明显变化或排名编码体积偏离基准超过约 12.5% 时，提前恢复比较。

`NewPCMRangeIndex` 为DeltaBitPack、LPC-Rice、Predictive Rice 和 Ranked Columnar 数据建立分区索引。索引借用压缩字节，使用期间应保持输入只读且有效。返回的样本由调用方持有。
