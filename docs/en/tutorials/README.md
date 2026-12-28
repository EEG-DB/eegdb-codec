# Build a file index

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/tutorials/README.md)

Use two blocks of 2560 INT16 samples. Store channel, start, count, algorithm, type, version and byte location per block. Verify a read of `[2500,2700)`.

1. Decode `[2500,2560)` in block one for 60 samples.
2. Subtract 2560 in block two and decode `[0,140)`.
3. Concatenate in order and compare all 200 samples with the source.
4. Move block two to 2600. Read only its first 100 samples and retain a gap of 40.

[Boundary checks](../decode/README.md)
