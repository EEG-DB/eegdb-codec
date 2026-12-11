# Signal / Format / Block / Segment 四层详解

本文聚焦 EEGDB Codec 管线中最核心的四层：`signal`、`format`、`block`、`segment`。 总览与目录见 [ARCHITECTURE.md](./ARCHITECTURE.md)。

This paper focuses on the four core layers of EEGDB Codec: `signal`, `format`, `block`, `segment`. For an overview and a catalogue, see [ARCHITECTURE.md](./ARCHITECTURE.md).

<a id="1-四层怎么叠在一起"></a>

## 1. 四层怎么叠在一起 / 1. How do four layers fold together?

以最常见的 **int16 PCM + BlockCodecBalanced** 为例：

For example, the most common **int16 PCM + BlockCodecBalanced**:

```
采样 []int16
    │
    ├─ path A（信号 + 可选块）
    │     segment 算段长
    │        ↓
    │     signal/deltabp 分段差分打包  →  inner（algo 倾向 0x01）
    │        ↓
    │     block.Wrap(LZ4/Zstd)        →  可能变成 0x10 / 0x11
    │
    ├─ path B（纯信号）
    │     signal/rice                 →  algo 0x17
    │
    └─ path C（格式容器，不经 block）
          format/flac 或 wavpack      →  algo 0x12 / 0x13

strategy 比谁最短 → 落盘 (payload, algo)
```

要点：

Key points:

| 层<br>Layer | 是否理解采样语义<br>Do you understand sampling semantics? | 典型产出<br>Typical outputs |
|----|------------------|----------|
| **signal** | 是<br>Yes. | 自研轻量压缩字节流<br>Self-research light compression bytes |
| **format** | 是（经完整编解码器）<br>Yes (completely coded) | 自包含 FLAC/WavPack 流<br>Self-include FLAC/WavPack Stream |
| **segment** | 否（只切窗）<br>No (windows only) | 段长数字 + EDBS 头约定<br>Long Number + EDBS Header |
| **block** | 否（只看字节）<br>No, operates on bytes only | `u32 innerLen \| 压缩字节`<br>`u32 innerLen \| compressed bytes` |

- **signal / format**：真正“懂波形”的压缩。<br>**signal / format**: really "know the waveform" compression.
- **segment**：给 signal（主要是 deltabp）以及 FLAC 帧长提供统一时间窗。<br>**segment**: Provide a single window of time for signal (mainly deltabp) and FLAC frame length.
- **block**：对已经压过的字节再做通用压缩；**format 路径一般不再套 block**。<br>**block**: Common compression of already pressed bytes; **format paths are generally no longer available in block**.

代码入口：

Code entry:

- 编码择优：`internal/codec/strategy/pcm.go`<br>Coding for merit: `internal/codec/strategy/pcm.go`
- 解码路由：`internal/codec/registry/register.go`<br>Decoding route: `internal/codec/registry/register.go`

---

<a id="2-signal--信号层"></a>

## 2. `signal` — 信号层 / 2.  `signal` - Signal level.

**路径**：`internal/codec/signal/{deltabp,rice,gorilla,simple8b,framebp,events}`

**path**: `internal/codec/signal/{deltabp,rice,gorilla,simple8b,framebp,events}`

**职责**：利用时间序列特性（相邻相关、可预测）把采样变成更小的字节流。

**function**: Turn sampling into a smaller byte stream using time-series characteristics (neighbored, relevant and predictable).

<a id="21-算法一览"></a>

### 2.1 算法一览 / 2.1 Summary of algorithms

| 包<br>Package | algo | 输入<br>Enter | 思路<br>Thinking. |
|----|------|------|------|
| `deltabp` | `0x01` | int16 / int32 | 存首值 + 差分，按统一 bit-width 打包<br>Save down value + differential, package by a flat bit-width |
| `rice` | `0x17` | int16 / int32 | 预测残差 + Rice 编码<br>Forecast disability + Rice encoding |
| `gorilla` | `0x03` | float32 / float64 | 相邻值 XOR，再压前导/尾随零<br>Adjacent XOR, press lead/tail zero |
| `simple8b` | `0x02` | int64 | 二阶差分 + Simple8b<br>2nd grade differential + Simple8b |
| `framebp` | `0x05` | int32 | 整帧 `min + 相对偏移` 位打包<br>Full frame `min + 相对偏移`-bit pack |
| `events` | `0x04` | Event | 字符串进字典，重复只存索引<br>String-in dictionary, repeat index only |

<a id="22-deltabitpack最重要的信号路径"></a>

### 2.2 Delta+BitPack（最重要的信号路径） / 2.2 Delta+BitPack (the most important signal path)

单段格式：

sector format:

```
[FirstValue 2B][BitWidth 1B][packed deltas…]
```

（int32 版本首值为 4B，头稍有不同，见 `segment.Int32DeltaBlobLen`。）

(Int32 version with a first value of 4B and slightly different head, see `segment.Int32DeltaBlobLen`.

流程：

Process:

1. `deltas[i] = samples[i] - samples[i-1]`
2. 找最大绝对值，确定有符号 `bitWidth`<br>Find maximum absolute value and determine a symbol `bitWidth`
3. 每个 delta 用 `bitWidth` 位写入位流<br>Every delta writes bits with `bitWidth`

**为什么有效**：EEG 相邻点变化通常远小于满量程，用 4～8 bit 存差分，比存完整 16 bit 省很多。

**, why the effective**: EEG neighbourhood changes are usually much smaller than the full range, with a difference of between 4 and 8 bits, which is much more than an entire 16bit.

**为什么必须再谈分段**：整段共用一个 `bitWidth`。若中间有一个大伪迹跳变，整段都会被撑到很宽。长序列因此交给 **segment + EDBS**（见第 3 节）。

**Why do we have to talk about another subparagraph**: one for the whole paragraph `bitWidth` . If there's a fake jump in the middle, the whole section will be held wide. The long sequence is therefore given to **segment + EDBS** (see section 3).

实现：

Achieved:

- 单段：`internal/codec/signal/deltabp/int16.go`、`int32.go`<br>Single paragraphs: `internal/codec/signal/deltabp/int16.go`, `int32.go`
- 分段：`internal/codec/signal/deltabp/segmented.go`<br>Sub-paragraph: `internal/codec/signal/deltabp/segmented.go`

<a id="23-其它信号算法简要"></a>

### 2.3 其它信号算法（简要） / 2.3 Other signal algorithms (simple)

- **Predictive Rice（0x17）**：用前值/线性等预测，对残差做自适应 Rice；自适应模式下常作为 deltabp 的竞品候选，通常**不**再套 block。<br>**Pririctive Rice (0x17)**: Self-adaptation of residuals with front values/linear, etc. Rice; under the self-adaptation model, which is often a candidate for deltabp, **is not a** reset block.
- **UVQ2 仿射整数化（0x1A）**：浮点先尝试表示为 `offset + integer × step`；无损候选必须逐位验证，有损候选必须逐样本验证最大绝对误差，再把整数交给 PCM Smallest。<br>**UVQ2 Simulation Integerization (0x1A)**: The floating point is first tried to be `offset + integer × step`: no-lose candidate must be certified on a case-by-case basis, and the candidate must verify the maximum absolute error by sample before handing over the whole number to PCM Smallest.
- **Gorilla XOR（0x03）**：不能从整数化获益时使用的浮点无损回退；常再套 LZ4/Zstd。<br>**Gorilla XOR (0x03)**: Floats that cannot be used to benefit from integerization do not recede; LZ4/Zstd is often available.
- **Simple8b（0x02）**：面向 int64 计数/时间戳类序列。<br>**Simple8b(0x02)**: Series for int64 count/time stamp.
- **Frame BitPack（0x05）**：适合值域较窄的 int32 块。<br>**Frame BitPack (0x05)**: Fits to a narrow field of int32.
- **Events dict（0x04）**：事件字符串字典化，可再套块压缩。<br>**Events dict(0x04)**: Event string dictionary, which can be compressed in blocks.

<a id="24-与-format-的边界"></a>

### 2.4 与 format 的边界 / 2.4 Boundary with format

| | signal | format |
|--|--------|--------|
| 复杂度<br>Complexity | 自研、格式小<br>Self-study, small format | 完整音频编解码器<br>Full Audio Codec |
| 压缩潜力<br>Compressive potential | 对 EEG 差分往往够用<br>Yes, EEG. The difference is always good enough. | 预测/残差更重，有时更小<br>Projections/disabilitys are more severe and sometimes smaller |
| 随机读<br>Read randomly | 分段后易做 range<br>It's easy to do after the split. | 需按帧 seek，实现更重<br>You need to seek and get more weight. |
| 与 block<br>With block | 常组合<br>Regular Group | 一般不组合<br>General Not Grouping |

---

<a id="3-segment--分段层"></a>

## 3. `segment` — 分段层 / `segment` - Sublevel

**路径**：`internal/codec/segment/`

**path**: `internal/codec/segment/`

**职责**：决定“多长切一段”，并提供扫描 EDBS 分段头所需的工具。 **自己不压缩**——它是给 deltabp（以及 FLAC 的 `blockSize`）用的“切刀”。

**responsibilities**: To decide “how long it should be” and to provide the tools needed for scanning the EDBS sub-sections. **does not compress** — it is a “clash knife” for deltabp (and `blockSize`) of FLAC.

<a id="31-段长怎么算"></a>

### 3.1 段长怎么算 / 3.1 The length of the period

```text
段长 = round(sampleRate × durationSec)   // 默认 durationSec = 1.0
采样率未知 → FallbackSamples = 250       // 约等于 250Hz × 1s
```

对应代码：`segment.SamplesForRate`。 公共 API 可通过 `codec.SetSegmentDurationSec` 覆盖默认 1 秒窗。

Correlation code: `segment.SamplesForRate`. Public API can overwrite the default 1 second window by `codec.SetSegmentDurationSec`.

`strategy.EncodeInt16` 中的用法：

Usage in `strategy.EncodeInt16`:

```go
segmentSize := segment.SamplesForRate(sampleRate)
delta, err := deltabp.EncodeSegmentedInt16(samples, segmentSize)
```

例子：256 Hz → 约 256 点/段；512 Hz → 约 512 点/段。

Example: 256 Hz <unk> about 256 points/paragraphs; 512 Hz <unk> about 512 points/paragraphs.

<a id="32-edbs-线格式"></a>

### 3.2 EDBS 线格式 / 3.2 EDBS Line Format

当 `len(samples) > segmentSize`：

When `len(samples) > segmentSize`:

```text
"EDBS" | u32 segment_count
  | u32 n0 | deltabp_blob0
  | u32 n1 | deltabp_blob1
  | ...
```

当 `len(samples) ≤ segmentSize`：

When `len(samples) ≤ segmentSize`:

- **不加** `"EDBS"` 头<br>**without** `"EDBS"` head
- 直接写裸 deltabp blob（短窗口编码）<br>Write a raw deltabp blob for a short window

解码时用 `segment.IsDeltaPayload` 判断是否分段：

When decoded, use `segment.IsDeltaPayload` to determine whether or not the sequences are:

- 无 magic → 整段当一个 deltabp 解<br>No magic <unk> as a deltabp solution
- 有 magic → 按段扫描；用 `Int16DeltaBlobLen` / `Int32DeltaBlobLen` 根据 `bitWidth` 算出每段 blob 长度，从而跳过无关段<br>has magic poached;scanning by segment; using `Int16DeltaBlobLen`  /  `Int32DeltaBlobLen` Based on `bitWidth` Calculates the length of each blob segment, thus skipping unrelated segments

<a id="33-为什么分段对读路径重要"></a>

### 3.3 为什么分段对读路径重要 / 3.3 Why is the segment important for reading paths

`DecodeSegmentedInt16Range(data, numSamples, start, end)` 可以：

`DecodeSegmentedInt16Range(data, numSamples, start, end)` can:

1. 跳过完全落在 `[start, end)` 之外的段（不解压）<br>Skips the segment that falls entirely outside `[start, end)` (unsolved)
2. 只解与区间相交的段，再切片输出<br>Just solve the intersections and slice the output.

这是“只读最后 1 秒某个通道”比解整 chunk 更快的基础。

This is the basis for "last read-only one second of a channel" faster than to solve chunk.

<a id="34-segment-也被-format-复用"></a>

### 3.4 segment 也被 format 复用 / 3.4 Segment has also been reused format

FLAC 编码里：

FLAC Code:

```go
blockSize := segment.SamplesForRate(sampleRate)
```

让 FLAC 帧长和 Delta 段长共用同一套时间窗约定，便于和系统其它部分对齐。

Allows the FLAC frame length and Delta segment to share a set of time-window engagements, which can be easily aligned with other parts of the system.

<a id="35-文件职责"></a>

### 3.5 文件职责 / 3.5 Documentation responsibilities

| 文件<br>Documentation | 作用<br>Role |
|------|------|
| `config.go` | 段时长、`SamplesForRate`、`FallbackSamples`<br>Time frame, `SamplesForRate`, `FallbackSamples` |
| `header.go` | `"EDBS"` magic、blob 长度推算、是否分段判断<br>`"EDBS"` magic, blob length extrapolation, branch judgement |

---

<a id="4-block--块压缩层"></a>

## 4. `block` — 块压缩层 / 4.  `block` - Block compression layer

**路径**：`internal/codec/block/`

**path**: `internal/codec/block/`

**职责**：把**已经压过的字节**再套一层通用压缩（LZ4 / Zstd）。 **不看采样、不做差分**，只处理 `[]byte`。

**Performance**: Placing an additional layer of generic compression (LZ4 / Zstd)**bytes** already under pressure**.**No sampling, no differentials**, only processing `[]byte` 。

<a id="41-线格式"></a>

### 4.1 线格式 / 4.1 Line Format

```text
u32 little-endian 内层长度 | LZ4 或 Zstd 压缩字节
```

落盘 `algo` 变为 `0x10`（LZ4）或 `0x11`（Zstd）。

Drop the plate. `algo` ♪ Turn into `0x10` (LZ4) or `0x11` (Zstd).

### 4.2 Wrap / Unwrap

`Wrap(inner, signalAlgo, blockCodec)`：

| `blockCodec` | 行为<br>Behaviour |
|--------------|------|
| `LZ4` / `Zstd` | 强制尝试对应算法<br>Force to try matching algorithms |
| `Smallest` | 小 payload 精确比较 LZ4/Zstd；大 payload 用首、中、尾有界 probe 选一个完整编码，并与原 `inner` 比大小<br>Small payload accurately compared LZ4/Zstd; Large pyload selects a full encoding with head, middle and end bound probe and size to the original `inner` |
| 其它<br>Other | 原样返回 `inner` + 原 `signalAlgo`<br>returns `inner` + old `signalAlgo` |

**关键规则：压完若不更短，退回原 `inner` + 原 `signalAlgo`。** 因此即使开了 Smallest，落盘仍可能是 `0x01`（裸信号层更优）。

**Key rule: If it is not too short, return the original `inner` + the former `signalAlgo`.** so that even if you open Smallest, it may still be `0x01` (natured signal layer better).

解码侧（registry）对 `0x10/0x11` 的典型路径：

Typical path for decoded side (registry) to `0x10/0x11`:

```text
Unwrap(payload) → 得到 signal 层 bytes → 再调 deltabp / gorilla / …
```

<a id="43-安全"></a>

### 4.3 安全 / 4.3 Security

`Unwrap` 在按头里的 `innerLen` 分配缓冲前，会检查 `maxInnerLen`（`DecodeLimit` / `MaxInnerSize`），防止恶意“压缩炸弹”。

`Unwrap` will inspect `maxInnerLen` (`DecodeLimit` / `MaxInnerSize`) to prevent malicious “compressive bombs” before the headline `innerLen` is allocated a buffer.

<a id="44-谁会用-block"></a>

### 4.4 谁会用 block / 4.4 Who's gonna use the block?

| 上层<br>Upper | 会套 block？<br>It's a setup. |
|------|----------------|
| deltabp / 大猩猩 / 简单 8b / 事件<br>deltabp / gorilla / simple8b / events | 会<br>Yes. |
| predictive rice（Smallest 候选）<br>Predicative ride (Smallest candidate) | 通常不套（直接当候选）<br>Usually not (direct candidate) |
| FLAC / WavPack | **不套**（strategy 里单独路径）<br>**does not have a** (strategy path) |

记忆：**signal 做语义压缩，block 对结果再榨一遍通用熵。**

Memory: **signal does semantic compression, block presses the results again.**

<a id="45-文件职责"></a>

### 4.5 文件职责 / 4.5 Documentation responsibilities

| 文件<br>Documentation | 作用<br>Role |
|------|------|
| `codec.go` | `BlockCodec` 枚举与解析<br>`BlockCodec` Count & Parsing |
| `wrap.go` | `Wrap` / `Unwrap`、LZ4/Zstd 实现<br>`Wrap` / `Unwrap`, LZ4/Zstd Achieved |
| `limits.go` | `InnerLenSize`、`MaxInnerSize`、`DecodeLimit` |
| `zstd_raw.go` | 其它 zstd 辅助（若存在）<br>Other zstd support (if available) |

---

<a id="5-format--格式容器层"></a>

## 5. `format` — 格式容器层 / `format` - Format Packaging Layer

**路径**：`internal/codec/format/{flac,wavpack}`

**path**: `internal/codec/format/{flac,wavpack}`

**职责**：用成熟音频编解码容器压 PCM，产出**自包含** payload（自带采样率、位深、帧结构等）。

**duty**: Decoding containers with mature audio is PCM, output **contains** payload (self-band sampling rate, bits, frame structure, etc.).

### 5.1 FLAC（algo `0x12`）

- 单通道 mono PCM → EEGDB 小头 + 标准 FLAC 流<br>Mono PCM <unk> EEGDB Small Head + Standard FLAC Stream
- 小头大致：`numSamples(u32) + sampleRate(u32)` + FLAC 字节<br>Small head approximate: `numSamples(u32) + sampleRate(u32)` + FLAC bytes
- 帧长使用 `segment.SamplesForRate`，与 Delta 段长对齐<br>Frame length with `segment.SamplesForRate`, aligned to Delta segment
- 多通道：`MCFB`（algo `0x14`）bundle，头里挂通道 ID + 一块多通道 FLAC 数据<br>Multichannel: `MCFB` (algo `0x14`) bookle, headline channel ID + one multi-channel FLAC data

公开转发：`pkg/codec/bundle.go` → `flac.EncodeMCFB*` / `ParseMCFB` 等。

Public transmittal: `pkg/codec/bundle.go` <unk> `flac.EncodeMCFB*` / `ParseMCFB` et al.

### 5.2 WavPack（algo `0x13`）

- **编码**：纯 Go `wvencode` 子包<br>**Encoding**: pure Go `wvencode` Subpack.
- **解码**：CGO `native/`（WavPack C 源码：`open_raw` / `unpack`）<br>**decoded**: CGO `native/`(WavPack C Source: `open_raw` / `unpack`)
- 头约 16 字节：`numSamples / sampleRate / bitsPerSample / streamVersion` + WavPack 流<br>Head about 16 bytes: `numSamples / sampleRate / bitsPerSample / streamVersion` + WavPack stream

<a id="53-在自适应模式中的角色"></a>

### 5.3 在自适应模式中的角色 / 5.3 Roles in self-adaptation models

`strategy` 按 `fast`、`balanced` 或 `smallest` 的目标在 format 与「deltabp+block / rice」之间选择。 指定 `BlockCodecFLAC` / `BlockCodecWavPack` 时，则只走对应 format 路径（不再跑 deltabp+block）。

`strategy` chooses between format and "deltabp+block / rice" by `fast`, `balanced` or `smallest`. When you specify `BlockCodecFLAC` / `BlockCodecWavPack`, only the format path is followed (do not run delttabp+block).

---

<a id="6-端到端编码与解码"></a>

## 6. 端到端：编码与解码 / End-to-end: code and decode

<a id="61-编码best-int16"></a>

### 6.1 编码（Smallest int16） / 6.1 Encoding (Smallest int16)

```text
1. segment.SamplesForRate(rate)           → 段长
2. deltabp.EncodeSegmentedInt16(...)      → 可能带 EDBS
3. block.Wrap(..., Smallest)                  → 可能变成 LZ4/Zstd
4. 同时尝试 Rice、FLAC、WavPack
5. pickSmallestCandidate                  → (payload, algo)
```

<a id="62-解码落盘为-0x11-zstd"></a>

### 6.2 解码（落盘为 `0x11` Zstd） / 6.2 Decoding (`0x11` Zstd)

```text
1. registry 匹配 AlgoZstd
2. block.Unwrap                           → EDBS 或裸 deltabp
3. deltabp.DecodeSegmentedInt16Range      → 按段解 [start, end)
```

<a id="63-解码落盘为-0x12-flac"></a>

### 6.3 解码（落盘为 `0x12` FLAC） / 6.3 Decoding (Colded to `0x12` FLAC)

```text
1. registry 直接进入 flac.DecodeInt16Range
2. 不经过 block，也不解析 EDBS
```

---

<a id="7-字节级拆解示例edbs--zstd"></a>

## 7. 字节级拆解示例（EDBS + Zstd） / 7. Example of byte dismantling (EDBS + Zstd)

假设最终 `algo = 0x11`，payload 形态：

Assume the final `algo = 0x11`, Payload form:

```text
┌────────────── block 层 ──────────────┐
│ u32 innerLen                         │
│ zstd( ... )                          │
│   ┌──────── signal/segment ────────┐ │
│   │ "EDBS"                         │ │
│   │ u32 segment_count              │ │
│   │ u32 n0 | [First|BW|deltas…]    │ │
│   │ u32 n1 | [First|BW|deltas…]    │ │
│   │ ...                            │ │
│   └────────────────────────────────┘ │
└──────────────────────────────────────┘
```

读区间时：

_Other Organiser

1. 先 `Unwrap` 得到整段 EDBS 字节（仍可能较大，但通常远小于原始 PCM）<br>`Unwrap` first gets the entire EDBS bytes (which may still be larger, but usually much smaller than the original PCM)
2. 扫描段头，跳过不相交段<br>Scan the section, skip the non-intersection.
3. 只对相交段做 `DeltaBitPackDecompress`<br>`DeltaBitPackDecompress` for intersection only

若 `algo = 0x01`（block 无收益退回），则**没有**外层 `u32 + zstd`，payload 直接从 `"EDBS"` 或裸 deltabp 开始。

If `algo = 0x01` (block returns no proceeds), **does not have a** outer layer `u32 + zstd`, payload starts directly from `"EDBS"` or nud deltabp.

---

<a id="8-记忆口诀"></a>

## 8. 记忆口诀 / 8. Memories

| 层<br>Layer | 一句话<br>One word. |
|----|--------|
| **signal** | 懂波形：差分、预测、XOR<br>Knowledge of wave shape: differentials, projections, XOR |
| **segment** | 切时间窗，避免 bit-width/帧长被尖峰毁掉，并支持区间读<br>Cut the time window, avoid bit-width/framework being destroyed by peaks, and support interregular reading |
| **block** | 不懂波形：对字节再 LZ4/Zstd；不更短就退回<br>No wave shape: byte re-lZ4/Zstd; return it before short |
| **format** | 整包音频编解码器，自包含，通常不套 block<br>Whole set of audio decodors, self-incorporated, usually without a block |

依赖方向（只能向下调用）：

Dependence direction (to be called down only):

```text
strategy / registry
    → signal + segment + block + format
        → pkg/wire（常量）
```

---

<a id="9-建议阅读代码顺序"></a>

## 9. 建议阅读代码顺序 / 9. Suggested order of the code

1. `internal/codec/strategy/pcm.go` — 四层如何被组合成候选<br>`internal/codec/strategy/pcm.go` - How did the four floors fit in?
2. `internal/codec/segment/config.go` + `header.go` — 段长与 EDBS<br>`internal/codec/segment/config.go` + `header.go` - Long and EDBS
3. `internal/codec/signal/deltabp/int16.go` + `segmented.go` — 信号 + 分段<br>`internal/codec/signal/deltabp/int16.go` + `segmented.go` - Signal + Sub-section
4. `internal/codec/block/wrap.go` — Wrap/Unwrap 与退回规则<br>`internal/codec/block/wrap.go` — Wrap/Unwrap and Return Rules
5. `internal/codec/format/flac/pcm.go`、`wavpack/pcm.go` — 自包含格式<br>`internal/codec/format/flac/pcm.go`, `wavpack/pcm.go` - Self-inclusion format
6. `internal/codec/registry/register.go` — 解码时如何按 algo 拆开这几层<br>`internal/codec/registry/register.go` - How do you decode these floors with the algo?
