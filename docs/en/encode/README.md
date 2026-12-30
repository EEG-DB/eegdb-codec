# Encode a signal block

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/encode/README.md)

Preserve order and coverage. Split at gaps to avoid treating padding as measurements.

1. Pass INT16 in `[]int16` and INT24 in `[]int32`. Verify sign and range.
2. Select explicitly with `EncodeInt16SamplesWithCodec(samples, codec.BlockCodecBalanced, 256)`. The last argument is the sample rate. Delta+BitPack chooses segment boundaries from the signal.
3. Commit ID, count and bytes together on success. Verify [channel order and descriptors](../../../pkg/codec/bundle.go) for bundles.

[Select a policy](../strategies/README.md) · [Read back](../decode/README.md)
