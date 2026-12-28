# C 解码接口

[文档目录](../../../README.md#文档目录) · [接口参考](README.md) · [English](../../en/reference/c.md)

在仓库根目录执行构建。Linux 输出 `bin/libeegdbcodec.so`，macOS 输出 `bin/libeegdbcodec.dylib`，Windows 文件名为 `eegdbcodec.dll`。

```bash
make codec-shared
```

按[公开头文件](../../../api/eegdb_codec.h)检查版本与支持组合。输出为小端字节，INT24 按 int32 准备空间。状态 0 成功，1 参数错误，2 解码失败，3 容量不足，4 不支持。只有容量不足时按返回长度调整缓冲区。
