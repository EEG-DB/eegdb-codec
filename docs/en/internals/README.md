# Codec call paths

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/internals/README.md)

Run `go test ./pkg/codec -run TestHalfOpenPCMRange` to check range boundaries.

Start in pcm.go with `EncodeInt16Samples` or supply a policy, rate and segment duration through the WithCodec variant. INT24 uses an int32 container. Strategy compares candidates and returns the selected identifier for decoder dispatch.

Adaptive selectors retain decisions by stream key. Bundle evaluation can try cached choices before exploring alternatives. Persist channel IDs and ordering. INT64 attempts delta-of-delta Simple8b with a raw fallback. Floating-point XOR and events have separate entry points.

Range decoding validates half-open positions against the original count, unwraps the actual representation and selects the appropriate channel or model. C exports check pointers and capacity. DecodeRaw checks support and returns little-endian bytes. Use the range test above for empty, complete and invalid intervals and the integration suites for cross-package contracts.
