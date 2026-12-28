# From block to recording

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/concepts/README.md)

For C3 at 256 Hz with ten-second blocks, the second starts at 2560. Local `[0,256)` corresponds to recording indices `[2560,2816)`.

- The container tracks channel, global start, coverage, byte offset and byte length.
- Decoding requires original count, type, actual algorithm and version. Byte length cannot determine count.
- Preserve channel order for bundles and the dictionary for referenced models.

[Build a reader](../tutorials/README.md)
