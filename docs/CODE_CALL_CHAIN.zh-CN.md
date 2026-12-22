# 编解码调用路径 / Codec call paths

从 [pcm.go](../pkg/codec/pcm.go) 跟踪 `EncodeInt16Samples`，或通过 `EncodeInt16SamplesWithCodec` 指定策略、采样率和分段时长。INT24 走 int32 入口。编码候选在 `internal/codec/strategy` 比较。返回的算法号参与解码分派。

## 追踪不同输入

- 连续流见 [adaptive_selector.go](../pkg/codec/adaptive_selector.go)。`NewAdaptiveSelector` 以分段时长和策略初始化。`EncodeInt16` 或 `EncodeInt24` 以通道键跟踪选择。联合编码可先尝试缓存，再评估候选。保存通道 ID 和通道顺序。
- INT64 见 [simple8b.go](../pkg/codec/simple8b.go)。编码器尝试二阶差分与 Simple8b，无法表示时可返回原始值。浮点 XOR 见 [gorilla.go](../pkg/codec/gorilla.go)，事件见 [events.go](../pkg/codec/events.go)。
- `DecodeInt16SamplesRange` 接受载荷、算法、总点数及相对块起点的半开范围。先验证边界，按实际算法解包。多通道还需指定目标通道，引用模型的块需提供外部字典。
- [C 导出](../cmd/eegdb-codec/export.go) 检查指针与容量。[DecodeRaw](../pkg/codec/cabi.go) 验证算法支持，返回小端原始字节和状态。

以 `go test ./pkg/codec -run TestHalfOpenPCMRange` 检查整段、空范围和非法边界。`go test ./test/integration/... ./test/security/...` 验证跨包与输入校验行为。

## English

Start in pcm.go with `EncodeInt16Samples` or supply a policy, rate and segment duration through the WithCodec variant. INT24 uses an int32 container. Strategy compares candidates and returns the selected identifier for decoder dispatch.

Adaptive selectors retain decisions by stream key. Bundle evaluation can try cached choices before exploring alternatives. Persist channel IDs and ordering. INT64 attempts delta-of-delta Simple8b with a raw fallback. Floating-point XOR and events have separate entry points.

Range decoding validates half-open positions against the original count, unwraps the actual representation and selects the appropriate channel or model. C exports check pointers and capacity. DecodeRaw checks support and returns little-endian bytes. Use the range test above for empty, complete and invalid intervals and the integration suites for cross-package contracts.
