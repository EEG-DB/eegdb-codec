<a id="shf1-shared-model-pcm"></a>

# SHF1 共用型号PCM / SHF1 shared-model PCM

`wire.AlgoSharedHuffman = 0x1D` 识别出一个 **自定义的** INT16/INT24 有效载荷。 它不是实验的 HXA1 归档。 一个块包含一个共享模型、 独立可解码帧索引目录和一个校验和。 不需要在另一个 SSTable/ chunk 中进行模型搜索 。 普通编码默认值没有改变; 写入器明确允许此选项 。

`wire.AlgoSharedHuffman = 0x1D` identifies a **self-contained** INT16/INT24 payload. It is not the experimental HXA1 archive. A chunk contains one shared model, an indexed directory of independently decodable frames, and a checksum. No model lookup in another SSTable/chunk is needed. Ordinary encoding defaults are unchanged; writers explicitly enable this candidate.

集装箱格式可单独使用`SHR1`/`AlgoSharedHuffmanRef`(0x1E). SHR1省略了模型树并装有非零模式ID,在头部为20;所附加的容器必须提供并检查该模型的完整性。它没有在无上下文的编码解码器中注册。`eegdb-storage`在其`SMD1`扩展元数据词典中坚持这些模型。SHF1本身仍然完全自成一体。字典模型被解析一次。SHR1范围读取器直接对照原有效载验证自己的CRC和目录,然后只解码相交的帧;没有构建临时的SHF1有效载。

Container formats may separately use `SHR1`/`AlgoSharedHuffmanRef` (0x1E). SHR1 omits the model tree and carries a nonzero model ID at header offset 20; the enclosing container must supply and integrity-check that model. It is not registered with the context-free codec decoder. `eegdb-storage` persists these models in its `SMD1` extended-metadata dictionary. SHF1 itself remains fully self-contained. The dictionary model is parsed once. SHR1 range readers validate their own CRC and directory directly against the original payload, then decode only the intersecting frames; no temporary SHF1 payload is constructed.

<a id="public-go-api"></a>

## 公开 Go API / Public Go API

```go
options := codec.SharedHuffmanOptions{
    FrameSamples: 160, // maximum one-second decode span at 160 Hz
    SampleRate: 160,
    SegmentDurationSec: 1,
    BlockCodec: codec.BlockCodecSmallest,
}
payload, algo, err := codec.EncodeInt16SharedHuffman(samples, options)
// Persist both payload and algo; algo may be an ordinary fallback.
decoded, err := codec.DecodeInt16SamplesRange(payload, algo, len(samples), 159, 481)
```

INT24使用`EncodeInt24SharedHuffman`和普通`DecodeInt32Samples*`. 短于4个帧的春克直接使用普通的策略. 较大块比较了完整的SHF1大小,包括模型,目录和CRC等;只有严格的减量选择了SHF1. 每个有效载荷最多可有1,048,576个样本,每个帧可有65,536个样本和65,536个帧. `FrameSamples`是一个最大值,而不是要求每个帧都有相同的长度.

INT24 uses `EncodeInt24SharedHuffman` and ordinary `DecodeInt32Samples*`. Chunks shorter than four frames use the ordinary policy directly. Larger chunks compare full SHF1 size, including model, directory and CRC, against that policy; only a strict reduction selects SHF1. At most 1,048,576 samples per payload, 65,536 samples per frame and 65,536 frames are allowed. `FrameSamples` is a maximum, not a requirement that every frame have the same length.

当 `algo == wire.AlgoSharedHuffman` :

For repeated ranges when `algo == wire.AlgoSharedHuffman`:

```go
reader, err := codec.NewSharedHuffmanReader(payload, wire.DataTypeADC_RAW_INT16, len(samples))
values, err := reader.ReadRange(159, 481) // int32 values for either PCM domain
```

阅读者拥有副本, 验证一次并保留已解析的模型。 它对同时读取范围是安全的 。 普通解码调用验证并在每次调用上解析 。 Range 读取时只读取相交帧( 包括这些帧中的预测器前缀) ; 它们不会重建前帧 。 打开一个读取器将整个有效载荷用于完整性, 所以它不是一个 I/ O 索引 API 。

The reader owns a copy, validates once and retains the parsed model. It is safe for concurrent range reads. Ordinary Decode calls validate and parse on each call. Range reads decode only intersecting frames (including the predictor prefix inside those frames); they do not reconstruct preceding frames. Opening a reader hashes the whole payload for integrity, so it is not an I/O index API.

<a id="wire-layout-version-1"></a>

## 第1版有线布局 / Wire layout, version 1

所有固定宽整数都是小的端数。 偏差相对于有效载荷启动值。 未使用/ 保留字节必须是零 。

All fixed-width integers are little endian. Offsets are relative to payload start. Unused/reserved bytes must be zero.

| Offset | Size | 字段<br>Field |
|---:|---:|---|
| 0 | 4 | ASCII `SHF1` |
| 4 | 1 | PCM比特: 16或24<br>PCM bits: 16 or 24 |
| 5 | 3 | Reserved zero |
| 8 | 4 | 样本总数<br>Total sample count |
| 12 | 4 | 最大框架样本容量<br>Maximum frame sample capacity |
| 16 | 4 | 实际帧数<br>Actual frame count |
| 20 | 4 | 模型字节长度<br>Model byte length |
| 24 | variable | Serialized model |
| next | 16 × frame count | Frame directory |
| next | variable | 框架机构,按目录顺序排列<br>Frame bodies, in directory order |
| last | 4 | IEEE CRC32 前面所有字节<br>IEEE CRC32 of all preceding bytes |

每个目录条目 :

Each directory entry:

| 输入中偏移<br>Offset in entry | Size | 字段<br>Field |
|---:|---:|---|
| 0 | 1 | Frame algorithm |
| 1 | 3 | Reserved zero |
| 4 | 4 | 框架样本计数<br>Frame sample count |
| 8 | 4 | Body offset |
| 12 | 4 | Body length |

身体跨度必须是相接的、非空的和不重叠的,在目录之后立即开始,然后在CRC之前结束。每个计数都在`[1, capacity]`中,其总和必须等于样本总计数。它接受遗留的等能SHF1和可适应的可变长框架。只允许原始(0x00)、直接DeltaBitPack(0x01)、PrevictiveRice(0x17)和共享的Huffman(0x1D) 。最后一个识别符表示一个框架体,而不是递归嵌入的SHF1容器。禁止包装/嵌入容器。

Body spans must be contiguous, nonempty and nonoverlapping, start immediately after the directory, and end immediately before the CRC. Every count is in `[1, capacity]`, and their sum must equal the total sample count. This accepts legacy equal-capacity SHF1 and adaptive variable-length frames. Only raw (0x00), direct DeltaBitPack (0x01), PredictiveRice (0x17) and shared Huffman (0x1D) are allowed. The last identifier denotes a frame body, not a recursively embedded SHF1 container. Wrappers/nested containers are forbidden.

该模型为二进制树,排列顺序为:字节`0`是一个内部节点,后面是左右树;字节`1`是一个叶子,后面是Go `encoding/binary`(ZigZag + base-128)所签名的花序;叶子含有被签名的第一分数;2,147,483,647个是逃生符号。符号必须是独一无二的,严格存在于`-2^bits`和`2^bits`之间。边界:4,096个叶子,代码深度为最多为32个KiB,有效载荷值为16个MiB。

The model is a binary tree in preorder: byte `0` is an internal node followed by left and right trees; byte `1` is a leaf followed by a Go `encoding/binary` signed varint (ZigZag + base-128). Leaves contain signed first differences; 2,147,483,647 is the escape symbol. It is always present. Symbols must be unique and differences lie strictly between `-2^bits` and `2^bits`. Bounds: 4,096 leaves, code depth at most 32, model at most 32 KiB, payload at most 16 MiB. The parser rejects unconsumed model bytes.

共享的 Huffman 框架以 int32 首个样本开始, 然后编码差异。 左/ 右边树对应于 0/1; 位数在每一个字节中被打包为最不显著位数。 逃出后会有一个签名的 int32 字节差异, 也是最不重要位数。 重建后的值必须保留在声明的 PCM 域内。 单叶树没有位数。 编码后的位数在样本数中是隐含的; 仅允许在最后字节中零 编码, 没有后缀字节 。

A shared Huffman frame begins with an int32 first sample, then encoded differences. Tree left/right edges correspond to 0/1; bits are packed least significant bit first in each byte. Escape is followed by a signed int32 literal difference, also least significant bit first. Reconstructed values must remain within the declared PCM domain. There is no bit for a single-leaf tree. The encoded bit count is implicit in the sample count; only zero padding to the final byte is permitted, with no trailing bytes.

首个 `max(1,min(N/4,32*frameSamples,32768))` 样本上的编码器列车。 它保留了4 095个最常见的差异; 其余的训练频率被分配用于逃生( 并有一个初始的假数 ) 。 铁丝网使用上升符号顺序。 每个框架将 Huffman 与 生/ Delta/ Rice 进行比较, 用精确的字节表示。 框架边界候选人包括一个正常的四分之一容量网格, 以及每个网格间隔中最昂贵的剩余过渡。 捆绑的动态程序将估计的目录、 热量、 字节板和 Huffman/ raw 成本最小化, 但以最大容量为限; 选定范围然后使用精确的四码比较。 这个编码器政策可能会在保留解码器格式的同时演变 。

The encoder trains on the first `max(1,min(N/4,32*frameSamples,32768))` samples. It retains the 4,095 most frequent differences; remaining training frequency is assigned to escape (with one initial pseudo-count). Ties use ascending symbol order. Each frame compares Huffman against raw/Delta/Rice by exact bytes. Frame boundary candidates include a regular quarter-capacity grid and the most expensive residual transition in each grid interval. A bounded dynamic program minimizes estimated directory, warmup, byte-padding and Huffman/raw costs subject to the maximum capacity; selected ranges then use the exact four-codec comparison. This encoder policy may evolve while preserving the decoder format.

<a id="storage-integration-and-rollout"></a>

## 储存集成和推出 / Storage integration and rollout

`eegdb-storage` 接受INT16/INT24块的新算法读取。 内部的 SSTable 写入器在写出任何块之前会显示 `EnableSharedHuffman(frameDurationSec)` , EDF 导入会显示公共的 `Options.ImportSharedHuffman` 旗 (默认虚构 ) 。 使用适应性无损的导入压缩; 固定的 FLAC、 固定的包装和丢失的导入会被拒绝。 进口商在其现有的 10/ 30/ 60- 秒窗口内使用四秒最大框架跨度; 自动选择实际的 SHF1 框架边框 。 它不会缓冲多个 WriteBlock 调用或更改实时冲洗/ compaction 政策。 现有的捆绑层仍然会比较完整的平板有效载荷和捆绑有效载有效载荷。 Writer 比较还保留一个已经较小的缓存分级算结果; 目前它重复一些基线工作 。

`eegdb-storage` accepts the new algorithm for INT16/INT24 chunk reads. The internal SSTable writer exposes `EnableSharedHuffman(frameDurationSec)` before writing any blocks, and EDF import exposes the public `Options.ImportSharedHuffman` flag (false by default). Use adaptive lossless import compression; fixed FLAC, fixed wrappers and lossy import are rejected for this option. The importer uses a four-second maximum frame span within its existing 10/30/60-second windows; actual SHF1 frame boundaries are selected automatically. It does not buffer multiple WriteBlock calls or change realtime flush/compaction policy. The existing bundle layer still compares complete scalar payloads with bundle payloads after shared encoding. Writer comparison also retains an already smaller cached scalar result; this currently duplicates some baseline work.

在启用任何写器之前, 应用更新的 Go/ C/ 存储读取器。 不需要 SSTable 版式或 C 函数签名更改, 但较老的读取者不理解算法 0x1D 。 用 `make gen` 重生成 C 常数并重建本地的库/ 轮. 发布代码后, 先更新存储模块被绑定的代码版本然后释放存储 。 本地配对测试使用 Go 工作空间; 已公布的依赖性不会故意更改为未发布/ 不存在的版本 。

Deploy updated Go/C/storage readers before enabling any writer. No SSTable layout or C function signature changes are required, but older readers do not understand algorithm 0x1D. Regenerate C constants with `make gen` and rebuild native libraries/wheels. Publish codec first, then update the storage module's pinned codec version before releasing storage. Local paired tests use a Go workspace; the published dependency is intentionally not changed to an unpublished/nonexistent version.

Do not reuse the experimental HXA1 throughput or reduction percentages as SHF1 release claims. Formal real-data results and commands are recorded in [历史实验记录](EXPERIMENTS.md).

Do not use the historical HXA1 throughput or reduction as SHF1 releasing lines. EXPERIMENTS.md ).

## Validation status

编码套件/全套套件测试、种族测试同时准备的读取、大约197,000起在三秒内进行模糊处决、生成C常数和通过本地共享图书馆建设、储存SSTable/域名/进口套件以及利用配对的本地工作空间通过新的公共进口选择测试。

Codec package/full-suite tests, race-tested concurrent prepared reads, about 197,000 fuzz executions in a three-second bounded run, generated C constants and native shared-library build passed. Storage SSTable/domain/import suites and new public import option tests passed using the paired local workspace.

更大的存储短套间仍然有`TestDBImport32Channels512HzCompressionRatio`在普通默认导入的情况下没有达到8%的合成文件大小阈值( 新选项是虚假的 ) 。 同样的阈值在两个仓库的干净头部快照上都失败了 : 对 `<0.08` 的生比 0.08022 ; 当前本地源在之前的平衡策略改变后产生 0. 1409 。 这个接受问题并没有被新的测试所隐藏或放松, 在不受限制的释放前必须分别解决 。

The broader storage short suite still has `TestDBImport32Channels512HzCompressionRatio` failing its 8% synthetic-file size threshold with ordinary default import (the new option is false). The same threshold fails on clean HEAD snapshots of both repositories: raw ratio 0.08022 against `<0.08`; current local sources produce 0.11409 after the prior Balanced strategy changes. This acceptance issue is not hidden or relaxed by the new tests and must be resolved separately before an unrestricted release.
