# Go 接口索引

[文档目录](../../../README.md#文档目录) · [接口参考](README.md) · [English](../../en/reference/go.md)

使用 [pkg/codec](../../../pkg/codec) 和 [pkg/wire](../../../pkg/wire)。通过 `go doc ./pkg/codec` 核对当前版本签名。

| 任务 | 入口 |
| --- | --- |
| PCM | [EncodeInt16Samples / DecodeInt16Samples](../../../pkg/codec/pcm.go) |
| 流式历史 | [NewAdaptiveSelector](../../../pkg/codec/adaptive_selector.go) |
| 事件字典 | [Events](../../../pkg/codec/events.go) |
| 联合编码 | [Bundles](../../../pkg/codec/bundle.go) |
| 重建误差 | [EEGQuality](../../../pkg/codec/quality.go) |
