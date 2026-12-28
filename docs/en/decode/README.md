# Verify range decoding

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/decode/README.md)

Call `DecodeInt16SamplesRange(payload, algo, count, start, end)` with the original block count as argument three. For a 7680-sample block:

| Range | Expected result |
| --- | --- |
| [0,7680) | Matches full decode |
| [256,512) | Returns 256 samples |
| [512,512) | Empty |
| [512,7681) | Out of bounds |

LZ4 and Zstd wrappers can require full expansion. Reuse the [shared-model reader](../formats/shared-huffman.md) for repeated SHF1 reads.
