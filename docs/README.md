# 编解码文档 / Codec documentation

[Go 示例与 C 解码库 / Go example and C decoder](../README.md)

Codec 只负责样本、事件和压缩载荷的编码与解码。数据库目录锁、导入状态、标注版本、人员权限和冻结快照由 Storage、Server 或 Studio 负责。
- [编码选择与包职责 / Selection and package roles](ARCHITECTURE.md)
- [载荷布局、算法号与版本 / Formats, IDs and versions](LAYERS.md)
- [调用路径与验证 / Call paths and verification](CODE_CALL_CHAIN.zh-CN.md)
- [共享模型格式 / Shared Huffman formats](SHARED_HUFFMAN.md)
- [基准场景与指标 / Workloads and metrics](BENCHMARK.md)

[基准入口 / Benchmark suite](../test/bench/README.md) · [C 头文件 / C header](../api/eegdb_codec.h)
