# 文档维护

[文档目录](../../README.md#文档目录) · [English](../en/contributing.md)

每章在根目录中英文 README 中登记，在章内目录链接到具体任务。两种语言使用相同的相对路径和代码块。提交前从仓库根目录运行 `python3 scripts/check_docs.py --examples`。

运行前先审查示例。使用独立的 Go 程序并在代码块前标记 `<!-- run -->`。检查器还会比对算法号与公开常量。

| 旧路径 | 新位置 |
| --- | --- |
| `docs/README.md` | [README.md](../../README.md) |
| `docs/LAYERS.md` | [formats/README.md](formats/README.md) |
| `docs/ARCHITECTURE.md` | [algorithms/README.md](algorithms/README.md) |
| `docs/BENCHMARK.md` | [benchmarks/README.md](benchmarks/README.md) |
| `docs/SHARED_HUFFMAN.md` | [formats/shared-huffman.md](formats/shared-huffman.md) |
| `docs/CODE_CALL_CHAIN.zh-CN.md` | [internals/README.md](internals/README.md) |
