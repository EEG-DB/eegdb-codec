# 共享 Huffman 载荷 / Shared Huffman payloads

`SHF1`（`0x1D`）在一个 INT16 或 INT24 块内保存模型、独立帧目录和校验和。`SHR1`（`0x1E`）在偏移 20 保存非零模型 ID，模型由外部容器提供和校验。Storage 把这些模型放在 `SMD1` 字典中。引用模型需要带上下文的读取器。

## 编解码

下例使用至少 481 点的 INT16 输入。检查每一步的错误。INT24 使用 `EncodeInt24SharedHuffman` 与 `DecodeInt32SamplesRange`。不足四帧走普通策略，其余情况比较包括模型、目录和 CRC 的完整大小，只有严格更小时选择 SHF1。重复读取 SHF1 可使用 `NewSharedHuffmanReader`，它复制并验证载荷，复用解析后的模型，支持并发范围读取。

## 帧格式

定长整数均为小端，偏移从载荷起点计算。保留位为零。每块最多 1,048,576 点、65,536 帧，每帧最多 65,536 点。帧体从目录末端连续排列到 CRC 之前，非空且无重叠。帧点数之和须等于总数。帧算法允许原始、Delta BitPack、Predictive Rice 和共享 Huffman。

模型按前序遍历编码二叉树。0 后跟左右子树，1 后跟带符号变长整数。叶值为一阶差分，逃逸符 2147483647 必须存在。最多 4096 个叶子、深度 32、模型 32 KiB、载荷 16 MiB。共享帧以 int32 首值开头，左右分支分别用 0 和 1，字节内低位在前。逃逸符后是 int32 差分，尾字节只能补零。

## Go 示例 / Go example

```go
options := codec.SharedHuffmanOptions{
    FrameSamples: 160, // maximum one-second decode span at 160 Hz
    SampleRate: 160,
    SegmentDurationSec: 1,
    BlockCodec: codec.BlockCodecSmallest,
}
payload, algo, err := codec.EncodeInt16SharedHuffman(samples, options)
if err != nil { panic(err) }
decoded, err := codec.DecodeInt16SamplesRange(payload, algo, len(samples), 159, 481)
if err != nil { panic(err) }
if len(decoded) != 322 { panic("unexpected range length") }
```

重复读同一个 SHF1 块时，`codec.NewSharedHuffmanReader(payload, wire.DataTypeADC_RAW_INT16, len(samples))` 创建一次性校验的读取器，`ReadRange` 返回 int32 数组。打开时会校验整个载荷。

For repeated SHF1 reads, instantiate `codec.NewSharedHuffmanReader` with the original payload, type and count. Opening checks the full payload. `ReadRange` returns int32 values for both PCM widths.

### SHF1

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

### 帧目录 / Frame directory

| 输入中偏移<br>Offset in entry | Size | 字段<br>Field |
|---:|---:|---|
| 0 | 1 | Frame algorithm |
| 1 | 3 | Reserved zero |
| 4 | 4 | 帧样本数<br>Frame sample count |
| 8 | 4 | Body offset |
| 12 | 4 | Body length |

### 基准 / Benchmarks

```bash
python3 scripts/benchmark.py --output /tmp/codec-shared \
  --filter '^BenchmarkCodec/.*/shared-huffman' --count 5
python3 scripts/benchmark.py --input /data/recording.edf \
  --output /tmp/codec-shared-edf --filter '^BenchmarkCodec/.*/shared-huffman' --count 5
```

## English

SHF1 is self-contained. SHR1 puts a nonzero model ID at offset 20 and resolves it through a verified container dictionary such as Storage’s SMD1. Use a reference-aware reader for SHR1. INT24 uses the int32 decoding API. The example assumes at least 481 samples. Check each error. Fewer than four frames use the ordinary policy. Otherwise select SHF1 only when the full payload including metadata is smaller. A reusable SHF1 reader owns a validated copy, keeps the parsed model and supports concurrent ranges.

Fixed-width values are little-endian. Offsets start at the payload and reserved fields are zero. Maximums are 1,048,576 samples, 65,536 frames and 65,536 samples per frame. Directory entries point to contiguous nonempty bodies between the directory and CRC. Counts must sum to the total. A body can be raw, Delta BitPack, Predictive Rice or shared Huffman.

Serialize the model in preorder. Zero introduces two subtrees and one introduces a signed varint leaf. First differences are unique and the escape symbol 2147483647 is mandatory. Limits are 4096 leaves, depth 32, 32 KiB of model and 16 MiB of payload. A shared frame starts with an int32 sample followed by differences. Left and right map to zero and one, least significant bit first. Escape introduces an int32 difference. Only final-byte zero padding is allowed.
