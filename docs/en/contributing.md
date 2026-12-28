# Maintenance

[Documentation](../../README.en.md#documentation) · [简体中文](../zh-CN/contributing.md)

Link chapters from both project READMEs and articles from their chapter. Keep paths and code blocks identical. Run `python3 scripts/check_docs.py --examples` from the repository root before committing.

Review examples before execution. Mark standalone Go programs with `<!-- run -->`. The checker also compares algorithm IDs with public constants.

| Old path | New location |
| --- | --- |
| `docs/README.md` | [README.en.md](../../README.en.md) |
| `docs/LAYERS.md` | [formats/README.md](formats/README.md) |
| `docs/ARCHITECTURE.md` | [algorithms/README.md](algorithms/README.md) |
| `docs/BENCHMARK.md` | [benchmarks/README.md](benchmarks/README.md) |
| `docs/SHARED_HUFFMAN.md` | [formats/shared-huffman.md](formats/shared-huffman.md) |
| `docs/CODE_CALL_CHAIN.zh-CN.md` | [internals/README.md](internals/README.md) |
