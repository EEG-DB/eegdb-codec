# EEGDB Codec 架构说明

本仓库实现 EEGDB 的**压缩编码 / 解压缩**（读路径为主）。数据写入仍由 EEGDB 服务端通过 TCP 上传 EDF/CDT 完成；上层语言绑定通过 C ABI 使用只读解码。

## 一句话心智模型

```
原始采样 → [信号层算法] → 可选 [块压缩 LZ4/Zstd] → 落盘 payload + algo 字节
读回时：payload + algo + 数据类型 → registry 路由 → 还原采样
```

编码时 `pkg/codec` 选算法并产出 `(payload, algo)`；解码时只看 `algo`，由 `internal/codec/registry` 派发到具体实现。

显式共享 Huffman 路径使用 `AlgoSharedHuffman (0x1D)` 与自包含 SHF1 多帧载荷。
码表和帧目录随 chunk 保存，范围读取只解码相交帧；重复读取可缓存已验证模型。
它通过独立 opt-in API 和 EDF 导入选项启用，不改变默认单秒编码策略。
格式、接口和升级顺序见 [SHARED_HUFFMAN.md](SHARED_HUFFMAN.md)。

## 目录总览

```
pkg/wire/              线协议常量与 Event 类型（唯一真源，零依赖）
pkg/codec/             对外公开的 encode/decode API（稳定门面）
internal/codec/        算法实现（外部不可 import）
  block/               二级块压缩：LZ4 / Zstd 包裹
  segment/             分段窗口（EDBS）与段长计算
  signal/              信号级算法（delta、rice、gorilla…）
  format/              容器级算法（FLAC、WavPack）
  strategy/            编码时候选算法择优（Best）
  registry/            解码路由表（按 algo 注册）
  lossy/               DWT / DCT / 浮点仿射整数化与误差约束量化
  multichannel/        MultiChannel Rice / Graph Rice bundle 实现
cmd/eegdb-codec/       C ABI 共享库（c-shared，只读解码）
api/                   生成的 C 头文件
gen/constants/         从 pkg/wire 生成 C 常量
test/bench|integration|security/
```

## 依赖方向（只能向下）

```
C ABI 调用方
       ↓
cmd/eegdb-codec (export.go)     ← 极薄的 //export 桥
       ↓
pkg/codec                       ← 公共 API + CABI 逻辑
       ↓
internal/codec/{strategy,registry,block,segment,signal,format}
       ↓
pkg/wire                        ← 常量真源（无向上依赖）
```

规则：

1. `pkg/wire` 零依赖，Go / C 常量都从这里生成。
2. 算法实现只放 `internal/codec/*`。
3. `pkg/codec` 只做门面：转发 encode 到 strategy/各实现，decode 到 registry。
4. `strategy.AdaptiveSelector` 统一维护 Best 历史选择与信号漂移判断；SSTable 不维护算法候选表。

Adaptive selector 对每个当前 chunk 只计算一次有界信号画像：数据较短时扫描全部相邻转移，较长时在首尾及中间位置抽取最多 32 个连续窗口。`fast` 最多分析 384 个真实相邻转移；`balanced` 先分析 768 个，仅在最优候选估值相差 6% 以内时细化到 2048 个；`smallest` 直接分析最多 2048 个。`fast` 仅使用低成本候选并禁用多通道 bundle；`balanced` 用成本模型判断额外压缩收益是否值得；`smallest` 以最小估算载荷为目标。稳定且画像未漂移的 stream 在审计期限前复用实际胜者，漂移或达到审计期限时恢复规划。

LPC-Rice 候选在探索时复用编码器的动态分区规则计算候选 partition 数量，按线格式分别估算头部、系数/起始样本和残差成本；当前阶数仍使用二阶先验，残差收益使用保守近似，只有选中或验证候选时才进行完整 LPC 分析。该布局扫描覆盖当前 chunk，稳定复用路径不增加此项扫描。

LPC-Rice 胜出后，selector 同时缓存其 EncodingPlan（partition 边界、阶数和系数）。后续稳定 chunk 复用模型，只重新计算当前 bias、residual 和 Rice 参数，并与一阶预测兜底比较。LPC partition 由 256 点帧的局部 roughness 动态组成：孤立瞬态使用短 partition，连续平稳帧合并到最多 2048 点；帧布局变化会立即使旧计划失效并触发完整分析。该路径优先压缩速度，不额外完整分析固定布局。

`smallest` 在 LPC 分析时额外做一轮互不重叠的相邻 partition 比较：合并后不超过 2048 点，且包含头部、系数、起始样本和字节对齐的实际码长严格更小时才合并。因此 LPC 载荷不会大于原候选布局，但不是全局最优分段搜索；`balanced` 与直接指定 LPC 的路径保留原布局。估算仍使用合并前的 partition 数量。缓存计划同时保存原候选布局和最终边界，以原布局检测漂移，复用最终边界和模型，不重复搜索合并。

上述 LPC 布局优化不改变原算法的 wire/SSTable 格式。另行显式启用的 SHF1
通过新算法号保存自己的帧目录，不改 SSTable 外层布局。当前多通道候选仍以
调用方给出的对齐通道组为边界；相关通道子组属于后续阶段。
5. `cmd/eegdb-codec` 不写业务逻辑，只把 C 参数转成 Go 再调 `pkg/codec`。

## 数据流

### 编码（写路径，Go 侧）

以 int16 PCM 为例（`EncodeInt16SamplesWithCodec`）：

1. `pkg/codec` → `strategy.EncodeInt16`
2. strategy 从当前 chunk 提取幅值范围、segment 最大差分位宽、重复差分比例，并按各 predictor/Rice 参数的码长结构估算抽样 residual bit cost
3. strategy 按 `BlockCodec` 生成候选并估算压缩载荷：
   - Delta+BitPack（可再包 LZ4/Zstd）
   - Predictive Rice / Adaptive PCM（自适应模式）
   - FLAC / WavPack（指定或自适应模式）
   - INT24 还包括 FrameBitPack
4. 预筛不具备收益的候选，按 `smallest` 或 `balanced` 对估算结果排序
5. 编码估算首选；在估值接近或首选实测偏差较大时验证一个挑战者，失败或实际载荷不如 raw 时回退，返回 `(payload, algo)`
6. 上层把 `algo` 与 chunk 元数据一起写入 EEGDB

多通道自适应模式使用相同流程。bundle 决策直接复用独立通道编码阶段产生的画像，避免再次扫描各通道；Graph Rice 对每个子通道最多查看 8 个候选父通道，先用 96 个分散转移粗筛，再仅对最优的 2 个候选计算完整 Rice 画像。估值包含 bundle 线格式头部、分帧头部和 SSTable channel descriptor。估算 bundle 不能优于已经编码的独立通道预算时，不执行多通道编码器。chunk 与 bundle 历史表都采用有界 LRU 淘汰。

浮点在自适应模式下检查可用的 `offset + integer × step` 映射是否能逐位还原，并与 Gorilla XOR → 可选块压缩（含 raw 回退）比较。有损 UV 模式逐样本验证误差后同样与 Gorilla/raw 比较。

### 解码（读路径）

1. 调用方提供：`dataType`、`algo`、`numSamples`、`payload`
2. Go：`registry.DecodeXxx(algo, …)` 查表调用已注册解码器
3. 若 `algo` 是 LZ4/Zstd：先 `block.Unwrap`，再解内层信号算法
4. C：经 C ABI `EEGDBCodecDecode` → `pkg/codec.DecodeRaw` → 同上

### 两层压缩长什么样

很多 PCM 路径是**两层**：

| 层 | 作用 | 典型 algo |
|----|------|-----------|
| 信号层 | 利用时间相关性（差分、预测、XOR） | `0x01` DeltaBitPack、`0x03` Gorilla、`0x17` Rice… |
| 块层 | 对信号层输出再做通用压缩 | `0x10` LZ4、`0x11` Zstd |

块层 wire 形态大致为：`u32 内层长度 | 压缩字节`。解压时先按 algo 拆块，再解信号层。

FLAC / WavPack 是**自包含格式**，一般不再套 LZ4/Zstd。

## 各包职责对照

### `pkg/wire` — 线协议真源

| 文件 | 作用 |
|------|------|
| `algo.go` | 压缩算法 ID（`0x01`…`0x1B`） |
| `datatype.go` | 数据类型（int16/int24/float…/event） |
| `event.go` | 事件结构体 |
| `config.go` | 默认分段时长（秒） |
| `manifest.go` | 供代码生成的常量列表 |

改常量后必须 `make gen`，同步 C。

### `pkg/codec` — 对外 API

| 文件 | 作用 |
|------|------|
| `pcm.go` | int16/int32 有损/无损 PCM 编解码入口 |
| `gorilla.go` | float32/float64 自动整数化与 Gorilla 回退 |
| `simple8b.go` | int64（delta-of-delta + simple8b） |
| `framebp.go` | int32 Frame BitPack |
| `events.go` | 事件编解码 |
| `config.go` | 导出 `BlockCodec*` 选项 |
| `segment.go` | 分段时长配置转发 |
| `bundle.go` / `multichannel.go` | 多通道 FLAC/Rice/GraphRice 稳定门面 |
| `adaptive_selector.go` / `adaptive_bundle.go` | 三档自适应选择门面 |
| `lossy_codec.go` / `lossy_policy.go` | 有损策略与稳定门面 |
| `float_uv.go` | 浮点无损/有损仿射整数化门面 |
| `quality.go` | 重建质量指标（RMSE/SNR/频带误差） |
| `cabi.go` | C ABI 状态码与 `DecodeRaw` |

### `internal/codec/signal/*` — 信号算法

| 包 | 算法 | 说明 |
|----|------|------|
| `deltabp` | Delta + BitPack | 差分后按位宽打包；长序列用 `EDBS` 分段 |
| `rice` | Predictive Rice | 预测残差 + Rice 编码 |
| `framebp` | Frame BitPack | 按帧位打包 int32 |
| `gorilla` | Gorilla XOR | 浮点时间序列经典 XOR 压缩 |
| `simple8b` | Simple8b | int64 整数打包 |
| `events` | Event dict | 事件字典/原始编码 |

### `internal/codec/format/*` — 格式容器

| 包 | 说明 |
|----|------|
| `flac` | 单通道 FLAC PCM；多通道 `MCFB` bundle |
| `wavpack` | 纯 Go 编码（`wvencode`）+ CGO 解码（`native`） |

### `internal/codec/lossy` / `multichannel`

- `lossy`：DWT、DCT、µV 定步长量化及其 wire 格式。
- `multichannel`：MultiChannel Rice 与 Graph Rice bundle；公共 API 仅从 `pkg/codec` 转发。

### `internal/codec/block` — 二级块压缩

`Wrap`：信号 payload → 尝试 LZ4/Zstd；Best 对小 payload 精确比较，对大 payload 用首、中、尾的 4 KiB probe 选择一个算法完整编码，避免同时物化两份大块结果。
`Unwrap`：按 algo 解出内层信号 payload。

### `internal/codec/segment` — 分段

按采样率 × 默认秒数算段长；`EDBS` magic 标识分段 Delta 载荷，避免整段一个大 delta 把位宽撑爆。

### `internal/codec/strategy` — 编码择优

`EncodeInt16` / `EncodeInt32`：按 `BlockCodec` 跑候选，取最短 payload；INT24 的 FrameBitPack 也在这里参与比较。`AdaptiveSelector` 维护稳定信号的 winner 缓存和漂移检测；多通道 bundle 的候选比较同样在本包完成。

### `internal/codec/registry` — 解码路由

`init()` 里 `registerInt16(algo, fn)` 等；解码只查 map，避免巨型 `switch` 膨胀。

### C ABI

```
make codec-shared  →  bin/libeegdbcodec.so（或 .dylib / .dll）
```

- `cmd/eegdb-codec/export.go`：`EEGDBCodecVersion` / `AlgoSupported` / `Decode`

## 常用算法 ID 速查

| Hex | 名称 | 典型用途 |
|-----|------|----------|
| `0x00` | None | 未压缩 / 透传 |
| `0x01` | DeltaBitPack | int16/int24 PCM 主路径 |
| `0x02` | DeltaOfDeltaS8b | int64 |
| `0x03` | GorillaXOR | float32/64 |
| `0x04` | RLE | 事件 |
| `0x05` | FrameBitPack | int32 |
| `0x10`/`0x11` | LZ4/Zstd | 包在信号层外 |
| `0x12`/`0x13` | FLAC/WavPack | 音频式无损 PCM |
| `0x14` | MultiChannelFLAC | 多通道 FLAC bundle |
| `0x15`/`0x16` | DWT/DCT Lossy | 变换有损 |
| `0x17`–`0x19` | Rice 系列 | 预测 / 多通道 / 图 |
| `0x1A` | UVQuantize | 浮点 µV → 整数 PCM |
| `0x1B` | AdaptivePCM | 分帧选择 Delta、Rice 或异常值修补 BitPack |

## 代码生成

```bash
make gen
```

会重写：

- `api/generated_wire.h`
- `api/eegdb_codec.h`

源在 `pkg/wire` + `gen/constants`；生成文件不要手改。

## 核心四层详解

`signal` / `format` / `block` / `segment` 的叠加关系、线格式与端到端示例，见：

→ **[LAYERS.md](./LAYERS.md)**

## 建议阅读顺序

1. `pkg/wire/algo.go`、`datatype.go` — 知道线上有哪些码
2. `pkg/codec/pcm.go` — 看公开 API 如何进出
3. [LAYERS.md](./LAYERS.md) — 四层含义与数据流
4. `internal/codec/strategy/pcm.go` — 编码如何选算法
5. `internal/codec/registry/register.go` — 解码如何路由
6. `pkg/codec/cabi.go` + `cmd/eegdb-codec/export.go` — 跨语言读路径

## Migration status

| Phase | Status |
|-------|--------|
| 0 Scaffolding | Done |
| 1 wire + block + segment | Done |
| 2 signal layer | Done |
| 3 format + wavpack | Done |
| 4 registry + facade | Done |
| 5 C ABI | Done |
| 6 benchmark + docs | Done |

估算质量测试 `TestPCMEstimatorOracleCorpus` 对 LPC 使用生产估算公式，再与穷举实际编码大小比较；避免把 LPC 的精确大小提前提供给估算排序。当前语料是合成样例，不能代表真实 EEG 数据的总体收益。

## 传输适配

`eegdb-codec` owns compression and decompression algorithms. It does not own
EEGDB's HTTP or TCP schemas, framing, authentication, request IDs, or protocol
code generation.

The public `BlockCodec` IDs are stable and transport-neutral:

| Codec | Public codec ID |
|---|---:|
| LZ4 | 0 |
| Zstd | 1 |
| FLAC | 2 |
| WavPack | 3 |
| Fast | 4 |
| Balanced | 5 |
| Smallest | 6 |

EEGDB Protobuf v1 reserves enum value `0` for `UNSPECIFIED`, so its transport
adapter maps explicit values using:

```text
protobuf BlockCodec = codec BlockCodec + 1
codec BlockCodec    = protobuf BlockCodec - 1
```

`UNSPECIFIED` is resolved by the EEGDB server to `BlockCodecBalanced`. This mapping
belongs in EEGDB and its clients; importing the database protocol into this
codec library would reverse the dependency direction.
