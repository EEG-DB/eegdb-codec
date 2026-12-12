<a id="shf1-shared-model-pcm"></a>

# SHF1 共享模型 PCM / SHF1 shared-model PCM

`wire.AlgoSharedHuffman = 0x1D` 表示一个 **自包含的** INT16/INT24 载荷。 一个块包含一个共享模型、 独立可解码帧索引目录和一个校验和。 不需要在另一个 SSTable/ chunk 中进行模型搜索 。 写入器显式启用此候选。

`wire.AlgoSharedHuffman = 0x1D` identifies a **self-contained** INT16/INT24 payload. A chunk contains one shared model, an indexed directory of independently decodable frames, and a checksum. No model lookup in another SSTable/chunk is needed. Writers explicitly enable this candidate.

容器格式可以使用`SHR1`/`AlgoSharedHuffmanRef`(0x1E). SHR1省略了模型树并装有非零模式ID,在头部为20;所附加的容器必须提供并检查该模型的完整性。它没有在无上下文的编码解码器中注册。`eegdb-storage`在其`SMD1`扩展元数据词典中坚持这些模型。SHF1本身仍然完全自成一体。字典模型被解析一次。SHR1范围读取器直接对照原有效载验证自己的CRC和目录,然后只解码相交的帧;没有构建临时的SHF1有效载。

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

INT24 使用`EncodeInt24SharedHuffman`和普通`DecodeInt32Samples*`. 短于 4 帧的数据块直接使用普通编码策略。 较大块比较了完整的SHF1大小,包括模型,目录和CRC等;只有严格的减量选择了SHF1. 每个有效载荷最多可有1,048,576个样本,每个帧可有65,536个样本和65,536个帧. `FrameSamples`是一个最大值,而不是要求每个帧都有相同的长度.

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

## 二进制布局 / Wire layout, version 1

固定宽度整数均为小端序，偏移相对于载荷起点，保留字节必须为零。

All fixed-width integers are little endian. Offsets are relative to payload start. Unused/reserved bytes must be zero.

| Offset | Size | 字段<br>Field |
|---:|---:|---|
| 0 | 4 | ASCII `SHF1` |
| 4 | 1 | PCM比特: 16或24<br>PCM bits: 16 or 24 |
| 5 | 3 | Reserved zero |
| 8 | 4 | 样本总数<br>Total sample count |
| 12 | 4 | 每帧最大样本数<br>Maximum frame sample capacity |
| 16 | 4 | 实际帧数<br>Actual frame count |
| 20 | 4 | 模型字节长度<br>Model byte length |
| 24 | variable | Serialized model |
| next | 16 × frame count | Frame directory |
| next | variable | 帧数据，按目录顺序排列<br>Frame bodies, in directory order |
| last | 4 | IEEE CRC32 前面所有字节<br>IEEE CRC32 of all preceding bytes |

每个目录条目 :

Each directory entry:

| 输入中偏移<br>Offset in entry | Size | 字段<br>Field |
|---:|---:|---|
| 0 | 1 | Frame algorithm |
| 1 | 3 | Reserved zero |
| 4 | 4 | 帧样本数<br>Frame sample count |
| 8 | 4 | Body offset |
| 12 | 4 | Body length |

帧数据必须连续、非空且不重叠，从目录末尾开始，到 CRC 前结束。每帧样本数在 `[1, capacity]` 内，总和等于总样本数；允许等长或变长帧。帧算法仅允许 raw（0x00）、DeltaBitPack（0x01）、PredictiveRice（0x17）和共享 Huffman（0x1D）。最后一项表示帧体编码，不是嵌套 SHF1 容器；不允许块压缩包装或嵌套容器。

Body spans must be contiguous, nonempty and nonoverlapping, start immediately after the directory, and end immediately before the CRC. Every count is in `[1, capacity]`, and their sum must equal the total sample count. Frames may have equal or variable lengths within the declared capacity. Only raw (0x00), direct DeltaBitPack (0x01), PredictiveRice (0x17) and shared Huffman (0x1D) are allowed. The last identifier denotes a frame body, not a recursively embedded SHF1 container. Wrappers/nested containers are forbidden.

模型按前序遍历序列化为二叉树：字节 `0` 表示内部节点，后接左右子树；字节 `1` 表示叶节点，后接 Go `encoding/binary` 的有符号 varint（ZigZag + base-128）。叶节点保存一阶差分，必须包含转义符号 2,147,483,647。符号不可重复，差分严格位于 `-2^bits` 与 `2^bits` 之间。最多 4,096 个叶节点，码深最多 32，模型最多 32 KiB，载荷最多 16 MiB。解析器拒绝多余模型字节。

The model is a binary tree in preorder: byte `0` is an internal node followed by left and right trees; byte `1` is a leaf followed by a Go `encoding/binary` signed varint (ZigZag + base-128). Leaves contain signed first differences; 2,147,483,647 is the escape symbol. It is always present. Symbols must be unique and differences lie strictly between `-2^bits` and `2^bits`. Bounds: 4,096 leaves, code depth at most 32, model at most 32 KiB, payload at most 16 MiB. The parser rejects unconsumed model bytes.

共享的 Huffman 框架以 int32 首个样本开始, 然后编码差异。 左/ 右边树对应于 0/1; 位数在每一个字节中被打包为最不显著位数。 逃出后会有一个签名的 int32 字节差异, 也是最不重要位数。 重建后的值必须保留在声明的 PCM 域内。 单叶树没有位数。 编码后的位数在样本数中是隐含的; 仅允许在最后字节中零 编码, 没有后缀字节 。

A shared Huffman frame begins with an int32 first sample, then encoded differences. Tree left/right edges correspond to 0/1; bits are packed least significant bit first in each byte. Escape is followed by a signed int32 literal difference, also least significant bit first. Reconstructed values must remain within the declared PCM domain. There is no bit for a single-leaf tree. The encoded bit count is implicit in the sample count; only zero padding to the final byte is permitted, with no trailing bytes.

编码器使用前 `max(1,min(N/4,32*frameSamples,32768))` 个样本训练，保留最常见的 4,095 个差分，其余频次归入转义符号，并为转义符号增加一个初始计数。同频符号按值升序处理。每帧比较 Huffman、raw、Delta 和 Rice 的实际大小。帧边界候选包含四分之一容量的规则网格和每个网格间隔内代价最高的残差跳变；有界动态规划按估算大小选取边界，再执行实际编码比较。

The encoder trains on the first `max(1,min(N/4,32*frameSamples,32768))` samples. It retains the 4,095 most frequent differences; remaining training frequency is assigned to escape (with one initial pseudo-count). Ties use ascending symbol order. Each frame compares Huffman against raw/Delta/Rice by exact bytes. Frame boundary candidates include a regular quarter-capacity grid and the most expensive residual transition in each grid interval. A bounded dynamic program minimizes estimated directory, warmup, byte-padding and Huffman/raw costs subject to the maximum capacity; selected ranges then use the exact four-codec comparison. This encoder policy may evolve while preserving the decoder format.

## 存储集成与验证 / Storage integration and validation

`eegdb-storage` 通过显式启用的 EDF 导入选项使用共享 Huffman。独立 SHF1 保存完整模型和帧目录；SHR1 引用由 SSTable 保存的模型字典。随机读取只需加载对应模型和相交的帧，无需解码前面的数据块。

`eegdb-storage` uses shared Huffman through an explicit EDF import option. SHF1 carries its model and frame directory; SHR1 references a model dictionary stored by the SSTable. Random reads load the model and intersecting frames without decoding preceding chunks.

使用真实 EDF 数据验证生产 API 和测量性能：

Validate the production API and measure performance with real EDF recordings:

```bash
python3 scripts/benchmark.py --output /tmp/codec-shared \
  --filter '^BenchmarkCodec/.*/shared-huffman' --count 5
python3 scripts/benchmark.py --input /data/recording.edf \
  --output /tmp/codec-shared-edf --filter '^BenchmarkCodec/.*/shared-huffman' --count 5
```

报告中应注明数据来源、样本类型、硬件、命令和代码版本。codec payload 大小不等于完整 SSTable 大小。

Reports should identify data provenance, sample types, hardware, commands and code revision. Codec payload size is not the size of a complete SSTable.
