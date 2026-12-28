# Go API index

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/go.md)

Import [pkg/codec](../../../pkg/codec) and [pkg/wire](../../../pkg/wire). Inspect installed signatures with `go doc ./pkg/codec`.

| Task | Entry point |
| --- | --- |
| PCM | [EncodeInt16Samples / DecodeInt16Samples](../../../pkg/codec/pcm.go) |
| Stream history | [NewAdaptiveSelector](../../../pkg/codec/adaptive_selector.go) |
| Event dictionary | [Events](../../../pkg/codec/events.go) |
| Joint coding | [Bundles](../../../pkg/codec/bundle.go) |
| Reconstruction error | [EEGQuality](../../../pkg/codec/quality.go) |
