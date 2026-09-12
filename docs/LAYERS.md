# Signal / Format / Block / Segment 四层详解

本文聚焦 EEGDB Codec 管线中最核心的四层：`signal`、`format`、`block`、`segment`。  
总览与目录见 [ARCHITECTURE.md](./ARCHITECTURE.md)。

## 1. 四层怎么叠在一起

以最常见的 **int16 PCM + BlockCodecBalanced** 为例：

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

| 层 | 是否理解采样语义 | 典型产出 |
|----|------------------|----------|
| **signal** | 是 | 自研轻量压缩字节流 |
| **format** | 是（经完整编解码器） | 自包含 FLAC/WavPack 流 |
| **segment** | 否（只切窗） | 段长数字 + EDBS 头约定 |
| **block** | 否（只看字节） | `u32 innerLen \| 压缩字节` |

- **signal / format**：真正“懂波形”的压缩。
- **segment**：给 signal（主要是 deltabp）以及 FLAC 帧长提供统一时间窗。
- **block**：对已经压过的字节再做通用压缩；**format 路径一般不再套 block**。

代码入口：

- 编码择优：`internal/codec/strategy/pcm.go`
- 解码路由：`internal/codec/registry/register.go`

---

## 2. `signal` — 信号层

**路径**：`internal/codec/signal/{deltabp,rice,gorilla,simple8b,framebp,events}`

**职责**：利用时间序列特性（相邻相关、可预测）把采样变成更小的字节流。

### 2.1 算法一览

| 包 | algo | 输入 | 思路 |
|----|------|------|------|
| `deltabp` | `0x01` | int16 / int32 | 存首值 + 差分，按统一 bit-width 打包 |
| `rice` | `0x17` | int16 / int32 | 预测残差 + Rice 编码 |
| `gorilla` | `0x03` | float32 / float64 | 相邻值 XOR，再压前导/尾随零 |
| `simple8b` | `0x02` | int64 | 二阶差分 + Simple8b |
| `framebp` | `0x05` | int32 | 整帧 `min + 相对偏移` 位打包 |
| `events` | `0x04` | Event | 字符串进字典，重复只存索引 |

### 2.2 Delta+BitPack（最重要的信号路径）

单段格式：

```
[FirstValue 2B][BitWidth 1B][packed deltas…]
```

（int32 版本首值为 4B，头稍有不同，见 `segment.Int32DeltaBlobLen`。）

流程：

1. `deltas[i] = samples[i] - samples[i-1]`
2. 找最大绝对值，确定有符号 `bitWidth`
3. 每个 delta 用 `bitWidth` 位写入位流

**为什么有效**：EEG 相邻点变化通常远小于满量程，用 4～8 bit 存差分，比存完整 16 bit 省很多。

**为什么必须再谈分段**：整段共用一个 `bitWidth`。若中间有一个大伪迹跳变，整段都会被撑到很宽。长序列因此交给 **segment + EDBS**（见第 3 节）。

实现：

- 单段：`internal/codec/signal/deltabp/int16.go`、`int32.go`
- 分段：`internal/codec/signal/deltabp/segmented.go`

### 2.3 其它信号算法（简要）

- **Predictive Rice（0x17）**：用前值/线性等预测，对残差做自适应 Rice；自适应模式下常作为 deltabp 的竞品候选，通常**不**再套 block。
- **UVQ2 仿射整数化（0x1A）**：浮点先尝试表示为 `offset + integer × step`；无损候选必须逐位验证，有损候选必须逐样本验证最大绝对误差，再把整数交给 PCM Best。
- **Gorilla XOR（0x03）**：不能从整数化获益时使用的浮点无损回退；常再套 LZ4/Zstd。
- **Simple8b（0x02）**：面向 int64 计数/时间戳类序列。
- **Frame BitPack（0x05）**：适合值域较窄的 int32 块。
- **Events dict（0x04）**：事件字符串字典化，可再套块压缩。

### 2.4 与 format 的边界

| | signal | format |
|--|--------|--------|
| 复杂度 | 自研、格式小 | 完整音频编解码器 |
| 压缩潜力 | 对 EEG 差分往往够用 | 预测/残差更重，有时更小 |
| 随机读 | 分段后易做 range | 需按帧 seek，实现更重 |
| 与 block | 常组合 | 一般不组合 |

---

## 3. `segment` — 分段层

**路径**：`internal/codec/segment/`

**职责**：决定“多长切一段”，并提供扫描 EDBS 分段头所需的工具。  
**自己不压缩**——它是给 deltabp（以及 FLAC 的 `blockSize`）用的“切刀”。

### 3.1 段长怎么算

```text
段长 = round(sampleRate × durationSec)   // 默认 durationSec = 1.0
采样率未知 → FallbackSamples = 250       // 约等于 250Hz × 1s
```

对应代码：`segment.SamplesForRate`。  
公共 API 可通过 `codec.SetSegmentDurationSec` 覆盖默认 1 秒窗。

`strategy.EncodeInt16` 中的用法：

```go
segmentSize := segment.SamplesForRate(sampleRate)
delta, err := deltabp.EncodeSegmentedInt16(samples, segmentSize)
```

例子：256 Hz → 约 256 点/段；512 Hz → 约 512 点/段。

### 3.2 EDBS 线格式

当 `len(samples) > segmentSize`：

```text
"EDBS" | u32 segment_count
  | u32 n0 | deltabp_blob0
  | u32 n1 | deltabp_blob1
  | ...
```

当 `len(samples) ≤ segmentSize`：

- **不加** `"EDBS"` 头
- 直接写裸 deltabp blob（短窗兼容）

解码时用 `segment.IsDeltaPayload` 判断是否分段：

- 无 magic → 整段当一个 deltabp 解
- 有 magic → 按段扫描；用 `Int16DeltaBlobLen` / `Int32DeltaBlobLen` 根据 `bitWidth` 算出每段 blob 长度，从而跳过无关段

### 3.3 为什么分段对读路径重要

`DecodeSegmentedInt16Range(data, numSamples, start, end)` 可以：

1. 跳过完全落在 `[start, end)` 之外的段（不解压）
2. 只解与区间相交的段，再切片输出

这是“只读最后 1 秒某个通道”比解整 chunk 更快的基础。

### 3.4 segment 也被 format 复用

FLAC 编码里：

```go
blockSize := segment.SamplesForRate(sampleRate)
```

让 FLAC 帧长和 Delta 段长共用同一套时间窗约定，便于和系统其它部分对齐。

### 3.5 文件职责

| 文件 | 作用 |
|------|------|
| `config.go` | 段时长、`SamplesForRate`、`FallbackSamples` |
| `header.go` | `"EDBS"` magic、blob 长度推算、是否分段判断 |

---

## 4. `block` — 块压缩层

**路径**：`internal/codec/block/`

**职责**：把**已经压过的字节**再套一层通用压缩（LZ4 / Zstd）。  
**不看采样、不做差分**，只处理 `[]byte`。

### 4.1 线格式

```text
u32 little-endian 内层长度 | LZ4 或 Zstd 压缩字节
```

落盘 `algo` 变为 `0x10`（LZ4）或 `0x11`（Zstd）。

### 4.2 Wrap / Unwrap

`Wrap(inner, signalAlgo, blockCodec)`：

| `blockCodec` | 行为 |
|--------------|------|
| `LZ4` / `Zstd` | 强制尝试对应算法 |
| `Best` | 小 payload 精确比较 LZ4/Zstd；大 payload 用首、中、尾有界 probe 选一个完整编码，并与原 `inner` 比大小 |
| 其它 | 原样返回 `inner` + 原 `signalAlgo` |

**关键规则：压完若不更短，退回原 `inner` + 原 `signalAlgo`。**  
因此即使开了 Best，落盘仍可能是 `0x01`（裸信号层更优）。

解码侧（registry）对 `0x10/0x11` 的典型路径：

```text
Unwrap(payload) → 得到 signal 层 bytes → 再调 deltabp / gorilla / …
```

### 4.3 安全

`Unwrap` 在按头里的 `innerLen` 分配缓冲前，会检查 `maxInnerLen`（`DecodeLimit` / `MaxInnerSize`），防止恶意“压缩炸弹”。

### 4.4 谁会用 block

| 上层 | 会套 block？ |
|------|----------------|
| deltabp / gorilla / simple8b / events | 会 |
| predictive rice（Best 候选） | 通常不套（直接当候选） |
| FLAC / WavPack | **不套**（strategy 里单独路径） |

记忆：**signal 做语义压缩，block 对结果再榨一遍通用熵。**

### 4.5 文件职责

| 文件 | 作用 |
|------|------|
| `codec.go` | `BlockCodec` 枚举与解析 |
| `wrap.go` | `Wrap` / `Unwrap`、LZ4/Zstd 实现 |
| `limits.go` | `InnerLenSize`、`MaxInnerSize`、`DecodeLimit` |
| `zstd_raw.go` | 其它 zstd 辅助（若存在） |

---

## 5. `format` — 格式容器层

**路径**：`internal/codec/format/{flac,wavpack}`

**职责**：用成熟音频编解码容器压 PCM，产出**自包含** payload（自带采样率、位深、帧结构等）。

### 5.1 FLAC（algo `0x12`）

- 单通道 mono PCM → EEGDB 小头 + 标准 FLAC 流
- 小头大致：`numSamples(u32) + sampleRate(u32)` + FLAC 字节
- 帧长使用 `segment.SamplesForRate`，与 Delta 段长对齐
- 多通道：`MCFB`（algo `0x14`）bundle，头里挂通道 ID + 一块多通道 FLAC 数据

公开转发：`pkg/codec/bundle.go` → `flac.EncodeMCFB*` / `ParseMCFB` 等。

### 5.2 WavPack（algo `0x13`）

- **编码**：纯 Go `wvencode` 子包
- **解码**：CGO `native/`（WavPack C 源码：`open_raw` / `unpack`）
- 头约 16 字节：`numSamples / sampleRate / bitsPerSample / streamVersion` + WavPack 流

### 5.3 在自适应模式中的角色

`strategy` 按 `fast`、`balanced` 或 `smallest` 的目标在 format 与「deltabp+block / rice」之间选择。
指定 `BlockCodecFLAC` / `BlockCodecWavPack` 时，则只走对应 format 路径（不再跑 deltabp+block）。

---

## 6. 端到端：编码与解码

### 6.1 编码（Best int16）

```text
1. segment.SamplesForRate(rate)           → 段长
2. deltabp.EncodeSegmentedInt16(...)      → 可能带 EDBS
3. block.Wrap(..., Best)                  → 可能变成 LZ4/Zstd
4. 同时尝试 Rice、FLAC、WavPack
5. pickSmallestCandidate                  → (payload, algo)
```

### 6.2 解码（落盘为 `0x11` Zstd）

```text
1. registry 匹配 AlgoZstd
2. block.Unwrap                           → EDBS 或裸 deltabp
3. deltabp.DecodeSegmentedInt16Range      → 按段解 [start, end)
```

### 6.3 解码（落盘为 `0x12` FLAC）

```text
1. registry 直接进入 flac.DecodeInt16Range
2. 不经过 block，也不解析 EDBS
```

---

## 7. 字节级拆解示例（EDBS + Zstd）

假设最终 `algo = 0x11`，payload 形态：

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

1. 先 `Unwrap` 得到整段 EDBS 字节（仍可能较大，但通常远小于原始 PCM）
2. 扫描段头，跳过不相交段
3. 只对相交段做 `DeltaBitPackDecompress`

若 `algo = 0x01`（block 无收益退回），则**没有**外层 `u32 + zstd`，payload 直接从 `"EDBS"` 或裸 deltabp 开始。

---

## 8. 记忆口诀

| 层 | 一句话 |
|----|--------|
| **signal** | 懂波形：差分、预测、XOR |
| **segment** | 切时间窗，避免 bit-width/帧长被尖峰毁掉，并支持区间读 |
| **block** | 不懂波形：对字节再 LZ4/Zstd；不更短就退回 |
| **format** | 整包音频编解码器，自包含，通常不套 block |

依赖方向（只能向下调用）：

```text
strategy / registry
    → signal + segment + block + format
        → pkg/wire（常量）
```

---

## 9. 建议阅读代码顺序

1. `internal/codec/strategy/pcm.go` — 四层如何被组合成候选
2. `internal/codec/segment/config.go` + `header.go` — 段长与 EDBS
3. `internal/codec/signal/deltabp/int16.go` + `segmented.go` — 信号 + 分段
4. `internal/codec/block/wrap.go` — Wrap/Unwrap 与退回规则
5. `internal/codec/format/flac/pcm.go`、`wavpack/pcm.go` — 自包含格式
6. `internal/codec/registry/register.go` — 解码时如何按 algo 拆开这几层
