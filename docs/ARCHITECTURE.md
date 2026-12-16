<a id="eegdb-codec-架构说明"></a>

# EEGDB Codec 架构说明 / EEGDB Codec framework description

本仓库实现 EEGDB 的**压缩编码 / 解压缩**（读路径为主）。数据写入仍由 EEGDB 服务端通过 TCP 上传 EDF/CDT 完成；上层语言绑定通过 C ABI 使用只读解码。

This warehouse is achieved EEGDB **Compressed Encoding / Decompressed** (reading path main). The data is still written by EEGDB Service end completed by uploading EDF/CDT via TCP; upper language binding through CABI using read-only decoding.

<a id="一句话心智模型"></a>

## 一句话心智模型 / A mind model.

```
原始采样 → [信号层算法] → 可选 [块压缩 LZ4/Zstd] → 落盘 payload + algo 字节
读回时：payload + algo + 数据类型 → registry 路由 → 还原采样
```

编码时 `pkg/codec` 选算法并产出 `(payload, algo)`；解码时只看 `algo`，由 `internal/codec/registry` 派发到具体实现。

The `pkg/codec` algorithm and output `(payload, algo)` when encoded; decoded with only `algo`, sent by `internal/codec/registry` to be realized.

显式共享 Huffman 路径使用 `AlgoSharedHuffman (0x1D)` 与自包含 SHF1 多帧载荷。 码表和帧目录随 chunk 保存，范围读取只解码相交帧；重复读取可缓存已验证模型。 它通过独立 opt-in API 和 EDF 导入选项启用，不改变默认单秒编码策略。 格式、接口和升级顺序见 [SHARED_HUFFMAN.md](SHARED_HUFFMAN.md)。

Visible shared Huffman path uses `AlgoSharedHuffman (0x1D)` and contains SHF1 multi-gauge payloads. Codesheets and frame directories are saved with chunk to read only decoded frames; double-readable cache validated models are enabled through independent opt-in API and EDF import options, without changing the default single-second coding policy. Formatting, interfaces and upgrade order can be found in [SHARED_HUFFMAN.md](SHARED_HUFFMAN.md).

<a id="目录总览"></a>

## 目录总览 / Overview of Contents

```
pkg/wire/              线协议常量与 Event 类型（唯一真源，零依赖）
pkg/codec/             对外公开的 encode/decode API（稳定门面）
internal/codec/        算法实现（外部不可 import）
  block/               二级块压缩：LZ4 / Zstd 包裹
  segment/             分段窗口（EDBS）与段长计算
  signal/              信号级算法（delta、rice、gorilla…）
  format/              容器级算法（FLAC、WavPack）
  strategy/            编码时候选算法择优（自适应模式）
  registry/            解码路由表（按 algo 注册）
  lossy/               DWT / DCT / 浮点仿射整数化与误差约束量化
  multichannel/        MultiChannel Rice / Graph Rice bundle 实现
cmd/eegdb-codec/       C ABI 共享库（c-shared，只读解码）
api/                   生成的 C 头文件
gen/constants/         从 pkg/wire 生成 C 常量
test/bench|integration|security/
```

<a id="依赖方向只能向下"></a>

## 依赖方向（只能向下） / Dependency direction (down only)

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

Rules:

1. `pkg/wire` 零依赖，Go / C 常量都从这里生成。<br>`pkg/wire` zero dependency, Go / C constants are generated from here.
2. 算法实现只放 `internal/codec/*`。<br>Algorithms achieve only `internal/codec/*`.
3. `pkg/codec` 只做门面：转发 encode 到 strategy/各实现，decode 到 registry。<br>`pkg/codec` Does Only: forward encode to strategy/achievement, descode to registry.
4. `strategy.AdaptiveSelector` 统一维护 自适应模式的选择记录与信号漂移判断；SSTable 不维护算法候选表。<br>`strategy.AdaptiveSelector` Unified maintenance of Smallest historical selection and signal drift judgement; STable does not maintain algorithm candidate.

Adaptive selector 对每个当前 chunk 只计算一次有界信号画像：数据较短时扫描全部相邻转移，较长时在首尾及中间位置抽取最多 32 个连续窗口。`fast` 最多分析 384 个真实相邻转移；`balanced` 先分析 768 个，仅在最优候选估值相差 6% 以内时细化到 2048 个；`smallest` 直接分析最多 2048 个。`fast` 仅使用低成本候选并禁用多通道 bundle；`balanced` 用成本模型判断额外压缩收益是否值得；`smallest` 以最小估算载荷为目标。稳定且画像未漂移的 stream 在审计期限前复用实际胜者，漂移或达到审计期限时恢复规划。

For each current chunk, Adaptive monitor calculates only one lined signal image: scan all adjacent transfers at a relatively short time and draw up to 32 continuous windows at the end and mid of a longer period. `fast` analyses up to 384 real next-door transfers; `balanced` analyses 768 first, with a 6 per cent internal breakdown of the best candidate valuation difference to 2048; `smallest` directly analyzes up to 2048. `fast` uses low-cost candidates and prohibits multi-channel bundle only; `balanced` uses cost models to determine whether additional compression gains are worth it; `smallest` targets the minimum estimated load. The stable and unfloating stremam returns or resumes planning when the audit deadline is reached.

LPC Rice 预估使用编码器的动态分区数量，分别计算帧头、系数、起始样本和残差的开销。在 `balanced` 模式下，窗口达到 1024 个样本时，预估器先从两端拟合候选模型，再从窗口内部均匀选取四段，每段 64 个样本。在相同位置比较量化后的 LPC 预测与四种固定预测的残差，用两者的位数差修正 Predictive Rice 基准。模型拟合失败时保留原先的保守估值。最终选择仍考虑编码成本。两种 Rice 编码共享参数搜索和 64 位读缓冲。

LPC Rice estimates charge for headers, coefficients, warm-up samples and residuals using the encoder’s proposed partition count. For `balanced` windows of at least 1,024 samples, the estimator fits a model at the ends and samples four evenly spaced runs of 64 values. It compares quantized LPC residuals with four fixed predictors at the same positions. Their bit cost difference adjusts the Predictive Rice baseline. Failed fits retain the conservative estimate. Selection still accounts for processing cost. Both Rice codecs share parameter search and a 64-bit read buffer.

LPC-Rice 胜出后，selector 同时缓存其 EncodingPlan（partition 边界、阶数和系数）。后续稳定 chunk 复用模型，只重新计算当前 bias、residual 和 Rice 参数，并与一阶预测兜底比较。LPC partition 由 256 点帧的局部 roughness 动态组成：孤立瞬态使用短 partition，连续平稳帧合并到最多 2048 点；帧布局变化会立即使旧计划失效并触发完整分析。该路径优先压缩速度，不额外完整分析固定布局。

Following the LPC-Rice win, selfctor also slows down its EncodingPlan (partition boundary, steps and coefficients). The successor stabilization chunk reuse model only recalculates the current bias, residual and Rice parameters and compares them to the first tier of prediction. The LPC Partation is made up of a partial roughness dynamic of 256 dot frames: Isolated transient use of short partitions, which are consolidated in a smooth frame to a maximum of 2048 points; change in frame layout immediately invalidates old plans and triggers full analysis. This path prioritizes compression speed without additional complete analysis of fixed layouts.

`smallest` 在 LPC 分析时额外做一轮互不重叠的相邻 partition 比较：合并后不超过 2048 点，且包含头部、系数、起始样本和字节对齐的实际码长严格更小时才合并。因此 LPC 载荷不会大于原候选布局，但不是全局最优分段搜索；`balanced` 与直接指定 LPC 的路径保留原布局。估算仍使用合并前的 partition 数量。缓存计划同时保存原候选布局和最终边界，以原布局检测漂移，复用最终边界和模型，不重复搜索合并。

`smallest` makes an additional, non-duplicative round of neighbouring parties comparison in LPC analysis: no more than 2048 points after consolidation and the actual sizes containing header, coefficient, initial sample and byte alignment are combined strictly more hours. Therefore, the LPC load will not be larger than the original candidate layout but will not be the best part of the global search; `balanced` retains the original layout with the path to which LPC is directly assigned. Estimates continue to use the pre-merger number of parties. The cache plan also saves the original candidate layout and final boundary to detect drift in the original layout, repeats the final border and model and does not repeat the search for integration.

LPC 编码保存分区布局、预测器和残差。另行显式启用的 SHF1 通过新算法号保存自己的帧目录，不改 SSTable 外层布局。当前多通道候选仍以 调用方给出的对齐通道组为边界。

The above-mentioned LPC layout optimizes the original algorithm's wire/ sttable format. A more visible version of SHF1 saves its frame directory through a new algorithm without changing the Sstable outer layout. The current multi-channel candidate is still bound by the alignment channel group given by the caller; the relevant channel subsystems are in subsequent stages.
5. `cmd/eegdb-codec` 不写业务逻辑，只把 C 参数转成 Go 再调 `pkg/codec`。<br>`cmd/eegdb-codec` doesn't write business logic, only converts the C parameter to Go and then transfers `pkg/codec`.

<a id="数据流"></a>

## 数据流 / Data stream

<a id="编码写路径go-侧"></a>

### 编码（写路径，Go 侧） / Encoding (write path, Go side)

以 int16 PCM 为例（`EncodeInt16SamplesWithCodec`）：

Take the example of int16 PCM (`EncodeInt16SamplesWithCodec`):

1. `pkg/codec` → `strategy.EncodeInt16`
2. strategy 从当前 chunk 提取幅值范围、segment 最大差分位宽、重复差分比例，并按各 predictor/Rice 参数的码长结构估算抽样 residual bit cost<br>Strategy extract range from the current chunk, segment maximum differential and repeat margin ratio, and estimate sample by long code structure of each predictor/Rice parameter
3. strategy 按 `BlockCodec` 生成候选并估算压缩载荷：<br>Strategy Generates Candidates and Estimates Compressed Loads by `BlockCodec`:
   - Delta+BitPack（可再包 LZ4/Zstd）<br>Delta+BitPack (repackable LZ4/Zstd)
   - Predictive Rice / Adaptive PCM（自适应模式）<br>Predicative Rice / Adaptive PCM (adaptation mode)
   - FLAC / WavPack（指定或自适应模式）<br>FLAC / WavPack (specify or self-adaptation mode)
   - INT24 还包括 FrameBitPack<br>INT24, which also includes FrameBitPack.
4. 预筛不具备收益的候选，按 `smallest` 或 `balanced` 对估算结果排序<br>Candidates without benefits for pre-screening, sorted by `smallest` or `balanced`
5. 编码估算首选；在估值接近或首选实测偏差较大时验证一个挑战者，失败或实际载荷不如 raw 时回退，返回 `(payload, algo)`<br>Encoding estimate first; validate a challenger when valuation closes or the preferred test deviation is high, or when failure or actual load is less than raw, back to `(payload, algo)`
6. 上层把 `algo` 与 chunk 元数据一起写入 EEGDB<br>Writing `algo` to EEGDB with chunk metadata

多通道预估复用独立编码时的通道统计量。除首通道外，Graph Rice 默认从最近 8 个候选父通道中按最多 96 个分散的相邻差分选出两个。每对通道最多抽取 6 段，每段最多 64 个样本。MC Rice 直接减去首通道，Graph Rice 还会使用与编码器相同的 Q12 规则拟合比例。预估包含帧头、流头和通道描述符。考虑到父通道会增加区间读取开销，`balanced` 在探索 Graph Rice 时要求预计至少节省独立编码大小的 约 7% 加 256 字节。试算预留了 1 个百分点的估算误差。实际编码后仍按实测大小和常规成本规则决定是否采用。`smallest` 不设这项试编码门槛。单通道和联合编码历史均采用有界 LRU。

Bundle estimation reuses statistics from independent encoding. In addition to the first channel, Graph Rice normally considers two parents shortlisted from the previous eight using up to 96 scattered transitions. Each pair is sampled in up to six runs of at most 64 samples. MC Rice subtracts the first channel directly. Graph Rice also fits a scale using the encoder’s Q12 rounding and limits. Estimates include frame headers, stream headers and channel descriptors. Because parent dependencies add work to range reads, `balanced` requires predicted savings of about 7% of the independent budget plus 256 bytes before exploring Graph Rice. This allows one percentage point of estimation error. The usual cost rule still applies to the measured size. The trial threshold does not apply to `smallest`. Both scalar and bundle histories use bounded LRU caches.

INT16 的 `smallest` 模式把 Graph Rice 的帧长下限从 256 点提高到 1024 点，上限仍为 2048 点。它在最近 64 路中分别累计同向和反向差分的绝对误差，取较小的总误差排序，仍只精算两路及首通道。预估、试编码和缓存复用采用相同策略。长帧减少重复的通道目录，但读取短区间时可能需要多解码一些样本。INT24、`balanced` 和直接调用 `EncodeGraphRiceInt16` 保持原策略。GRF2 格式和解码器不变。

In INT16 `smallest` mode, Graph Rice uses a 1024-sample frame minimum and the existing 2048-sample maximum. It ranks the previous 64 channels by the smaller of two total absolute transition errors, one for each polarity. Only two shortlisted channels and the first channel enter exact trials. Estimation, encoding and cache reuse share this policy. Longer frames reduce directory overhead but may increase short-range decode work. INT24, `balanced` and direct `EncodeGraphRiceInt16` calls retain the standard policy. The GRF2 format and decoder are unchanged.

`SelectBundleInt16WithProfiles` 和 `SelectBundleInt24WithProfiles` 在缓存检查和重新选择之间共享一次联合预估。Graph Rice 按帧重新拟合父通道系数，根据当前最小字节数和 Rice 位数下界淘汰候选。每个通道只写出最终方案的码流。解码时，`DecodeGraphRiceInt16Channels` 和 `DecodeGraphRiceInt24Channels` 接收通道下标列表及半开样本区间，按请求顺序返回。每帧只解码所请求通道及其依赖，同一父通道只解码一次。

`SelectBundleInt16WithProfiles` and `SelectBundleInt24WithProfiles` share one joint estimate between cache checks and exploration. Graph Rice fits parent coefficients per frame and prunes candidates using the current byte budget and a lower bound on Rice bit cost. Only the winning plan emits a bitstream for each channel. `DecodeGraphRiceInt16Channels` and `DecodeGraphRiceInt24Channels` take channel indices and a half-open sample range, returning results in request order. Each frame decodes only requested channels and their ancestors, reconstructing each shared parent once.

浮点在自适应模式下检查可用的 `offset + integer × step` 映射是否能逐位还原，并与 Gorilla XOR → 可选块压缩（含 raw 回退）比较。有损 UV 模式逐样本验证误差后同样与 Gorilla/raw 比较。

Floating point checks whether available `offset + integer × step` maps can be returned to place and compares with Gorilla XOR <unk> optional block compression (including raw back). The same comparison is made after the UV model has been sample-by-sampled error.

<a id="解码读路径"></a>

### 解码（读路径） / Decoding (read path)

1. 调用方提供：`dataType`、`algo`、`numSamples`、`payload`<br>Caller: `dataType`, `algo`, `numSamples`, `payload`
2. Go：`registry.DecodeXxx(algo, …)` 查表调用已注册解码器<br>Go: `registry.DecodeXxx(algo, …)` check to call a registered decodator
3. 若 `algo` 是 LZ4/Zstd：先 `block.Unwrap`，再解内层信号算法<br>If `algo` is LZ4/Zstd: first `block.Unwrap`, then decipher the internal signal algorithm
4. C：经 C ABI `EEGDBCodecDecode` → `pkg/codec.DecodeRaw` → 同上<br>C: Idem by CABI `EEGDBCodecDecode` <unk> `pkg/codec.DecodeRaw`

<a id="两层压缩长什么样"></a>

### 两层压缩长什么样 / What's the look of a two-storey compression?

很多 PCM 路径是**两层**：

There's a lot of PCM on the path to **, two floors,**:

| 层<br>Layer | 作用<br>Role | 典型 algo<br>Typical algo |
|----|------|-----------|
| 信号层<br>Signal Layer | 利用时间相关性（差分、预测、XOR）<br>Use of time relevance (discounts, projections, XOR) | `0x01` DeltaBitPack,`0x03` 大猩猩,`0x17` 大米... ...<br>`0x01` DeltaBitPack、`0x03` Gorilla、`0x17` Rice… |
| 块层<br>Block Layer | 对信号层输出再做通用压缩<br>Do a general compression of the signal layer output. | `0x10` LZ4、`0x11` Zstd |

块层 wire 形态大致为：`u32 内层长度 | 压缩字节`。解压时先按 algo 拆块，再解信号层。

The wire form is approximately: `u32 内层长度 | 压缩字节`. Press the algo to decompress first and then decipher the signal layer.

FLAC / WavPack 是**自包含格式**，一般不再套 LZ4/Zstd。

FLAC / WavPack is **'s own format**, which is generally no longer available under LZ4/Zstd.

<a id="各包职责对照"></a>

## 各包职责对照 / Individual sets of duties

<a id="pkgwire--线协议真源"></a>

### `pkg/wire` — 线协议真源 / `pkg/wire` — Line True Source

| 文件<br>Documentation | 作用<br>Role |
|------|------|
| `algo.go` | 压缩算法 ID（`0x01`…`0x1B`）<br>Compression algorithm ID (`0x01`... `0x1B`) |
| `datatype.go` | 数据类型（int16/int24/float…/event）<br>Data type (int16/int24/float.../event) |
| `event.go` | 事件结构体<br>Event Structure |
| `config.go` | 默认分段时长（秒）<br>Default segment length (sec) |
| `manifest.go` | 供代码生成的常量列表<br>List of constants for code generation |

改常量后必须 `make gen`，同步 C。

Change the constant to `make gen`, sync C.

<a id="pkgcodec--对外-api"></a>

### `pkg/codec` — 对外 API / `pkg/codec` — External API

| 文件<br>Documentation | 作用<br>Role |
|------|------|
| `pcm.go` | int16/int32 有损/无损 PCM 编解码入口<br>Int16/int32 Impairment/No Damage PCM Decoding Entry |
| `gorilla.go` | float32/float64 自动整数化与 Gorilla 回退<br>Float32/ float64 Automatic Integerization and Gorilla Back |
| `simple8b.go` | int64(delta-of-delta + simple8b) (英语).<br>int64（delta-of-delta + simple8b） |
| `framebp.go` | int32 框架比特包<br>int32 Frame BitPack |
| `events.go` | 事件编解码<br>Event decode |
| `config.go` | 导出 `BlockCodec*` 选项<br>Export `BlockCodec*` Options |
| `segment.go` | 分段时长配置转发<br>Segment Configuration & Forward |
| `bundle.go` / `multichannel.go` | 多通道 FLAC/Rice/GraphRice 稳定门面<br>Multi-channel FLAC/Rice/GraphRice Stable Front |
| `adaptive_selector.go` / `adaptive_bundle.go` | 三档自适应选择门面<br>The third set adapts to the front of the door. |
| `lossy_codec.go` / `lossy_policy.go` | 有损策略与稳定门面<br>Disruption of strategy and stability. |
| `float_uv.go` | 浮点无损/有损仿射整数化门面<br>Floating point undamaged/defaming integerized front |
| `quality.go` | 重建质量指标（RMSE/SNR/频带误差）<br>Reconstruct quality indicators (RMSE/SNR/frequency band error) |
| `cabi.go` | C ABI 状态码与 `DecodeRaw`<br>CABI status code and `DecodeRaw` |

<a id="internalcodecsignal--信号算法"></a>

### `internal/codec/signal/*` — 信号算法 / `internal/codec/signal/*` — Signal algorithm

| 包<br>Package | 算法<br>Algebra | 说明<br>Annotations |
|----|------|------|
| `deltabp` | Delta + BitPack | 差分后按位宽打包；长序列用 `EDBS` 分段<br>wide-packing after differential; long sequences in `EDBS` |
| `rice` | Predictive Rice | 预测残差 + Rice 编码<br>Forecast disability + Rice encoding |
| `framebp` | Frame BitPack | 按帧位打包 int32<br>Pack by frame int32 |
| `gorilla` | Gorilla XOR | 浮点时间序列经典 XOR 压缩<br>Classic XOR compression of floating point time series |
| `simple8b` | Simple8b | int64 整数打包<br>Int64 Pack Integer |
| `events` | Event dict | 事件字典/原始编码<br>Event Dictionary/ Original Encoding |

<a id="internalcodecformat--格式容器"></a>

### `internal/codec/format/*` — 格式容器 / `internal/codec/format/*` - Format Container

| 包<br>Package | 说明<br>Annotations |
|----|------|
| `flac` | 单通道 FLAC PCM；多通道 `MCFB` bundle<br>Single channel FLAC PCM; multi-channel `MCFB` bookle |
| `wavpack` | 纯 Go 编码（`wvencode`）+ CGO 解码（`native`）<br>Pure Go Encoding (`wvencode`) + CGO Decoding (`native`) |

### `internal/codec/lossy` / `multichannel`

- `lossy`：DWT、DCT、µV 定步长量化及其 wire 格式。<br>`lossy`: DWT, DCT, μV step long quantification and its wire format.
- `multichannel`：MultiChannel Rice 与 Graph Rice bundle；公共 API 仅从 `pkg/codec` 转发。<br>`multichannel`: Multichannel Rice and Graph Rice roundle; Public API forwards only from `pkg/codec`.

<a id="internalcodecblock--二级块压缩"></a>

### `internal/codec/block` — 二级块压缩 / `internal/codec/block` — Secondary block compression

`Wrap`：信号 payload → 尝试 LZ4/Zstd；Smallest 对小 payload 精确比较，对大 payload 用首、中、尾的 4 KiB probe 选择一个算法完整编码，避免同时物化两份大块结果。 `Unwrap`：按 algo 解出内层信号 payload。

`Wrap`: signal payload <unk> try LZ4/Zstd; Smallest compares small payload precisely, and selects an algorithm full-coding with 4 KiB probe of the top, middle and end of the pyload, avoiding two large blocks at the same time. `Unwrap`: decipher the inner layer by algo

<a id="internalcodecsegment--分段"></a>

### `internal/codec/segment` — 分段 / `internal/codec/segment` — Sub-paragraph

按采样率 × 默认秒数算段长；`EDBS` magic 标识分段 Delta 载荷，避免整段一个大 delta 把位宽撑爆。

Long by sample rate x default seconds; `EDBS` mass identification sub-delta payload to avoid a large delta bit wide bursting in the whole segment.

<a id="internalcodecstrategy--编码择优"></a>

### `internal/codec/strategy` — 编码择优 / `internal/codec/strategy` - Encoding Excellence

`EncodeInt16` / `EncodeInt32`：按 `BlockCodec` 跑候选，取最短 payload；INT24 的 FrameBitPack 也在这里参与比较。`AdaptiveSelector` 维护稳定信号的 winner 缓存和漂移检测；多通道 bundle 的候选比较同样在本包完成。

`EncodeInt16` / `EncodeInt32`: The shortest candidate for running on `BlockCodec` is payload; INT24 's FrameBitPack is also involved in the comparison. `AdaptiveSelector` maintains a stable signal's winner cache and drift detection; the multi-channel rounder comparison is also completed in this package.

<a id="internalcodecregistry--解码路由"></a>

### `internal/codec/registry` — 解码路由 / `internal/codec/registry` — Decoding route

`init()` 里 `registerInt16(algo, fn)` 等；解码只查 map，避免巨型 `switch` 膨胀。

`init()` Lee. `registerInt16(algo, fn)` Wait; decode only map, avoid giants `switch` Inflated.

### C ABI

```
make codec-shared  →  bin/libeegdbcodec.so（或 .dylib / .dll）
```

- `cmd/eegdb-codec/export.go`：`EEGDBCodecVersion` / `AlgoSupported` / `Decode`

<a id="常用算法-id-速查"></a>

## 常用算法 ID 速查 / Common algorithm ID Quick Check

| Hex | 名称<br>Name | 典型用途<br>Typical uses |
|-----|------|----------|
| `0x00` | None | 未压缩 / 透传<br>Uncompressed / Passage |
| `0x01` | DeltaBitPack | int16/int24 PCM 主路径<br>Int16/int24 PCM Main Path |
| `0x02` | DeltaOfDeltaS8b | int64 |
| `0x03` | GorillaXOR | float32/64 |
| `0x04` | RLE | 事件<br>Events |
| `0x05` | FrameBitPack | int32 |
| `0x10`/`0x11` | LZ4/Zstd | 包在信号层外<br>It's wrapped outside the signal level. |
| `0x12`/`0x13` | FLAC/WavPack | 音频式无损 PCM<br>Audio without loss PCM |
| `0x14` | MultiChannelFLAC | 多通道 FLAC bundle<br>Multiple Channels FLAC Bundle |
| `0x15`/`0x16` | DWT/DCT 损失<br>DWT/DCT Lossy | 变换有损<br>Change is damaging. |
| `0x17`–`0x19` | Rice 系列<br>Rice Series | 预测 / 多通道 / 图<br>Forecast / Multi-channel / Chart |
| `0x1A` | UVQuantize | 浮点 µV → 整数 PCM<br>Float μV<unk> Integer PCM |
| `0x1B` | AdaptivePCM | 分帧选择 Delta、Rice 或异常值修补 BitPack<br>Frame selection Delta, Rice or BitPack fixes for anomalies |

<a id="代码生成"></a>

## 代码生成 / Code Generation

```bash
make gen
```

会重写：

Rewrite:

- `api/generated_wire.h`
- `api/eegdb_codec.h`

源在 `pkg/wire` + `gen/constants`；生成文件不要手改。

Source in `pkg/wire` + `gen/constants`; generate files without manual changes.

<a id="核心四层详解"></a>

## 核心四层详解 / Four levels of detail.

`signal` / `format` / `block` / `segment` 的叠加关系、线格式与端到端示例，见：

`signal`  /  `format`  /  `block`  /  `segment` for example:

→ **[LAYERS.md](./LAYERS.md)**

<a id="建议阅读顺序"></a>

## 建议阅读顺序 / Suggested order of reading

1. `pkg/wire/algo.go`、`datatype.go` — 知道线上有哪些码<br>`pkg/wire/algo.go`, `datatype.go` -- know what numbers are on the line.
2. `pkg/codec/pcm.go` — 看公开 API 如何进出<br>`pkg/codec/pcm.go` — See how public API gets in and out
3. [LAYERS.md](./LAYERS.md) — 四层含义与数据流<br>[LAYERS.md](./LAYERS.md) — Four Layers Meaning and Data Flow
4. `internal/codec/strategy/pcm.go` — 编码如何选算法<br>`internal/codec/strategy/pcm.go` — How the code is selected
5. `internal/codec/registry/register.go` — 解码如何路由<br>`internal/codec/registry/register.go` — How to decode the route
6. `pkg/codec/cabi.go` + `cmd/eegdb-codec/export.go` — 跨语言读路径<br>`pkg/codec/cabi.go` + `cmd/eegdb-codec/export.go` - Cross-linguistic Read Path

## 估算质量验证 / Estimator validation

估算质量测试 `TestPCMEstimatorOracleCorpus` 对 LPC 使用生产估算公式，再与穷举实际编码大小比较；避免把 LPC 的精确大小提前提供给估算排序。当前语料是合成样例，不能代表真实 EEG 数据的总体收益。

`TestPCMEstimatorOracleCorpus` uses production estimation formulas for LPCs, then compares them with the full number of actual coding sizes; and avoids providing LPCs in advance to order estimates. The current language is a synthetic sample that does not represent the total benefit of real EEG data.

<a id="传输适配"></a>

## 传输适配 / Transfer fit.

`eegdb-codec`拥有压缩和解压算法,它不拥有EEGDB的HTTP或TCP schemas,框架,认证,请求ID,或协议代码生成.

`eegdb-codec` owns compression and decompression algorithms. It does not own EEGDB's HTTP or TCP schemas, framing, authentication, request IDs, or protocol code generation.

公开的`BlockCodec`身份证是稳定的,运输中立的:

The public `BlockCodec` IDs are stable and transport-neutral:

| 编码器<br>Codec | 公共编码ID<br>Public codec ID |
|---|---:|
| LZ4 | 0 |
| Zstd | 1 |
| FLAC | 2 |
| WavPack | 3 |
| Fast | 4 |
| Balanced | 5 |
| Smallest | 6 |

EEGDB Protobuf v1 为`UNSPECIFIED`保留了`0`等值,因此其运输适配器使用:

EEGDB Protobuf v1 reserves enum value `0` for `UNSPECIFIED`, so its transport adapter maps explicit values using:

```text
protobuf BlockCodec = codec BlockCodec + 1
codec BlockCodec    = protobuf BlockCodec - 1
```

`UNSPECIFIED`由EEGDB服务器解决至`BlockCodecBalanced`. 此映射属于EEGDB及其客户端; 将数据库协议导入到这个编码库将扭转依赖方向.

`UNSPECIFIED` is resolved by the EEGDB server to `BlockCodecBalanced`. This mapping belongs in EEGDB and its clients; importing the database protocol into this codec library would reverse the dependency direction.

<a id="ap16-archive"></a>

## 候选预算 / Candidate costs

`balanced` 与 `smallest` 在首次选型时复用 Delta 分段位宽，按补码所需最小位数打包，并细化 Rice 与 LPC 估算。多通道自适应编码比较 MC Rice、Graph Rice 和独立通道。显式 `flac` 模式保留多通道 FLAC。直接位打包字典最多容纳 16 个值。长游程和下述有序字典另有独立的编码规则。

Both `balanced` and `smallest` reuse measured Delta segment widths and refine Rice and LPC estimates during selection. Adaptive bundles compete using MC Rice, Graph Rice and independent channels. Explicit `flac` mode supports multi-channel FLAC. The 16-value limit applies only to the direct bit-packed dictionary.

## INT16 归档候选 / INT16 archive candidates

`smallest` 先按原策略产生独立通道候选，缓存命中时同样比较。至少 256 点时再试 AP16 归档编码。把采样均匀分为最多 2048 点的独立帧，波形统计发生变化时允许五种帧类型混合使用，小波试算明显落后时最多跳过三帧后复查，仅当整个 AP16（含目录、帧头、填充）严格小于原候选才采用。联合编码保留原始试算预算，返回前按实际独立编码总大小复核。区间解码仅重建相交帧。

The INT16 `smallest` selector first computes its original scalar candidate, including on cache hits. From 256 samples onward it also compares an AP16 container with independent frames of up to 2048 samples. Changes in the waveform can trigger competition among all five frame types. When wavelet coding loses by over 5%, the encoder skips up to three wavelet trials before checking again. The complete payload must shrink including all headers and padding. Bundle selection retains its original trial budget but checks the final size against the actual scalar budget.

- AP16 type 4 uses two levels of reversible integer CDF 5/3 lifting with symmetric boundaries. It differences the coarsest low band, then writes three one-byte Rice parameters followed by a continuous Rice stream in low, coarse detail, fine detail order.
- AP16 type 5 uses four-tap normalized LMS on first differences with Q14 weights updated from reconstructed samples. A single byte initializes the Rice shift. The folded residual mean then updates after every sample. The encoder and decoder share integer state transitions in `internal/codec/signal/adaptivepcm/archive.go`.
- Both reset at frame boundaries. The outer algorithm remains `AlgoAdaptivePCM`. Reading these frames requires a decoder with AP16 type 4 and type 5 support. INT24 and AP16 types 1–3 retain their original interpretation.

## 残差编码与双参考预测 / Residual coding and two-reference prediction

这些扩展保持整数采样无损。读取新载荷需要同步升级解码端。已有导入档位和 API 保持原样。

- `balanced` 和 `smallest` 可用 Columnar 模式 4。把跨度不超过 65535 的稀疏 ADC 电平排序，最多 4096 个电平。字典保存首值、最小间距、每个间距的 2 位增量及例外值。按时间顺序的序号用预测 Rice 编码，解码先检查序号边界再查字典。
- ERCE v3 的 `k=63` 表示稀疏分区。按无符号变长整数交替存零残差个数和非零残差的 ZigZag 值。尾部允许仅有零个数，全部为零时分区数据为空。分区首样本保持原样。
- `smallest` 可试用 `AlgoRANS`（0x20）。RA1 头记录位宽、一阶或二阶预测、旁路低位数、样本数和按块估算的 16 符号频率表。每 2048 点重置状态。单块上限 2²⁰ 点，超过时跳过候选。预测及模型只从该块产生，编码预算包含目录和全部帧。
- Graph Rice 的归档搜索会从已选参考中试算一个双参考候选。GRRB v2 的 16 字节通道项把第二参考序号加一放在长度字段高 16 位，低 16 位为长度。双参考的两个 Q12 系数各用有符号 16 位表示，乘积相加后统一舍入。两条路径只能指向前面的通道。每路含自身最多依赖 16 路，索引 0 至 63 的共同依赖只算一次，超出部分保守累加。区间读取按需重建，帧间相互独立。
- Delta BitPack 只移除差分共有的低位零，保留原始首值。位宽字节的最高位标识额外的移位字节。计入该字节仍能缩小才启用。
- amd64 运行时检查 AVX2。加速 INT16/INT32 差分统计、INT16 的 8/16 位差分打包及 Rice 的一至三阶差分残差。其余平台、短输入和 `-tags purego` 走普通 Go 实现。

The ranked dictionary (Columnar mode 4) stores up to 4096 ordered levels in a span of 65535 and codes their ordinals with predictive Rice. ERCE v3 reserves parameter 63 for zero runs followed by nonzero folded residuals. Shifted Delta BitPack sets the high width bit, adds a shift byte and preserves the original seed. AVX2 changes only the execution path.

The `smallest` selector can also try predictive rANS (0x20) with one static model per chunk and 2048-sample restart intervals. GRRB v2 supports a second parent with a second signed Q12 coefficient. Referenced channels always precede their children and the dependency count per output is bounded at 16 including the output itself. Readers need support for the new payloads.
