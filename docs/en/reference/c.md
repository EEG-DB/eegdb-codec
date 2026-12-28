# C decoder

[Documentation](../../../README.en.md#documentation) · [Reference](README.md) · [简体中文](../../zh-CN/reference/c.md)

Build at the repository root. Outputs include `bin/libeegdbcodec.so` on Linux, `bin/libeegdbcodec.dylib` on macOS and `eegdbcodec.dll` on Windows.

```bash
make codec-shared
```

Use the [public header](../../../api/eegdb_codec.h) to check versions and supported pairs. Output is little-endian. Reserve int32 slots for INT24. Status 0 means success, 1 invalid input, 2 decode failure, 3 short buffer and 4 unsupported pair. Resize from the returned length on status 3.
