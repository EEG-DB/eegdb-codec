<a id="eegdb-codec-代码调用链"></a>

# eegdb-codec 代码调用链 / eegdb-codec Code Call Chain

本文以当前源码为准，只展开 `eegdb-codec` 仓库中的编码、解码和质量评估调用链。上层数据库如何保存 payload、服务端如何传输数据，不属于本文范围。

This is based on the current source code, and only the code, decoding, and quality assessment call chain in `eegdb-codec` repository. How the upper-level database saves payload and how the service end transmits data does not fall within the scope of this document.

<a id="1-包边界"></a>

## 1. 包边界 / 1. Packed borders

- `pkg/codec`：稳定的 Go 公共入口，负责参数类型转换和返回线协议算法号。<br>`pkg/codec`: A stable Go public entrance, responsible for the conversion of parameter types and the return line protocol algorithm.
- `pkg/wire`：算法号、默认分段时长等线协议定义。<br>`pkg/wire`: Algorithmic number, definition of a default long line agreement.
- `internal/codec/strategy`：信号画像、候选估算、策略选择和具体编码编排。<br>`internal/codec/strategy`: Signal image, candidate estimation, policy selection and specific coding.
- `internal/codec/segment`：按采样率和时长分段，并组织可区间解码的段数据。<br>`internal/codec/segment`: By sampling rate and length of time, and organize decodeable segment data.
- `internal/codec/block`：可选的 LZ4/Zstd 外层包装。<br>`internal/codec/block`: Optional LZ4/Zstd outer packaging.
- `internal/codec/registry`：根据算法号分派解码器。<br>`internal/codec/registry`: Assignment of code decoders according to algorithm.
- `internal/codec/format`：各无损、有损和第三方格式的具体实现。<br>`internal/codec/format`: Undamaged, compromised and specific realization of third-party formats.

编码结果始终由 `payload + wire.Algo` 共同描述；调用方必须同时保存两者。

The coding results are always described by `payload + wire.Algo`; the caller must save both.

<a id="2-整数-pcm-编码入口"></a>

## 2. 整数 PCM 编码入口 / 2. Integer PCM Encoding Entry

### INT16

```text
codec.EncodeInt16Samples
  -> EncodeInt16SamplesWithCodec(Balanced, sampleRate=0, 默认分段时长)
  -> strategy.EncodeInt16
     -> 根据 BlockCodec 选择固定算法或自适应策略
     -> 生成信号层 payload
     -> block.Wrap（策略允许时尝试外层压缩）
  -> 返回 payload, algo
```

<a id="int24-宿主数据"></a>

### INT24 宿主数据 / INT24 Host Data

```text
codec.EncodeInt32Samples
  -> EncodeInt32SamplesWithCodec
  -> strategy.EncodeInt32
  -> 返回 payload, algo
```

这里的 `int32` 是 INT24 样本的宿主类型；原始候选按每样本 3 字节计算和存储。

The `int32` here is the host type for an INT24 sample; the original candidate is calculated and stored by 3 bytes per sample.

`EncodeInt16SamplesPreferred` / `EncodeInt32SamplesPreferred` 用于复用先前选中的无损算法。需要对当前块重新画像和审计时，应使用 `AdaptiveSelector`。

`EncodeInt16SamplesPreferred` / `EncodeInt32SamplesPreferred` is used to reuse the previously selected no-lose algorithm. `AdaptiveSelector` should be used when reimaging and auditing the current block.

<a id="3-自适应-pcm-选择链"></a>

## 3. 自适应 PCM 选择链 / Self-adapted PCM selection chain

Balanced、BestSpeed、BestRatio 等自适应模式走估算驱动的选择流程，而不是无条件把所有候选完整编码一遍：

Balanced, BestSpeed, BestRatio and others take the estimation-driven selection process instead of encode all candidates unconditionally:

```text
strategy.EncodeInt16 / EncodeInt32
  -> profileValuesForMode
     -> 按策略预算采样
     -> 统计一阶/二阶差分、位宽、Rice 残差、分段分布等 SignalProfile
  -> estimateInt16Payloads / estimateInt24Payloads
     -> 估算 Raw、Delta、Delta-of-Delta、Predictive Rice、LPC Rice 等候选大小
  -> applyPCMPolicyEstimates
     -> 按 SelectionMode 过滤并计入算法成本
  -> rankPayloadEstimates
  -> encodeEstimatedPCMPlans
     -> 先只编码估算优胜者
     -> 必要时编码挑战者验证
     -> 按实际大小与策略成本确定结果
     -> 压缩不划算或候选失败时回退 Raw
```

以下情况会触发挑战者验证：前两名估算接近、估算误差较大，或实际编码结果没有优于 Raw。该机制避免“估算失准直接固化错误选择”，同时保留只物化少量候选的性能收益。

This mechanism avoids the “direct fixation error option” of estimating miscalculation, while retaining performance gains from materializing only a small number of candidates.

<a id="4-跨块复用与审计"></a>

## 4. 跨块复用与审计 / 4. Cross-block reuse and audit

```text
codec.NewAdaptiveSelector
  -> AdaptiveSelector.EncodeInt16 / EncodeInt24
     -> 首块或画像漂移：完整画像并规划
     -> 稳定块：复用 preferred algo、估算比例和 EncodingPlan
     -> 到达审计间隔：重新比较候选
     -> 根据实际/估算偏差更新尺度
```

复用状态包含上一算法、画像、估算修正比例和审计计数。画像漂移、编码失败或定期审计都可能使选择器重新规划，因此复用不是永久锁定算法。

Re-use status includes the previous algorithm, image, estimated revision ratio and audit count. Image drifting, code failure or periodic auditing may result in reprogramming of the selector, so reuse is not a permanent lockup algorithm.

<a id="5-分段与块包装"></a>

## 5. 分段与块包装 / 5. Sub-section and block packaging

信号层编码器用 `segment.SamplesForRate(sampleRate, durationSec)` 计算段长。分段头保存定位信息，使 `Decode*SamplesRange` 可以只恢复 `[start, end)` 覆盖到的段。

The signal layer encoder uses `segment.SamplesForRate(sampleRate, durationSec)` to calculate the length of a segment. The branch header saves location information so that `Decode*SamplesRange` can restore only the part that `[start, end)` covers.

信号层 payload 产生后：

Payload after generation:

```text
strategy.EncodeInt16 / EncodeInt32
  -> block.Wrap(inner, signalAlgo, blockCodec)
     -> None：直接返回 inner
     -> LZ4 / Zstd：压缩并写入内部算法号和原长度
     -> Adaptive：抽样判断，再选择值得尝试的包装器
     -> 包装后不更小：保留原信号 payload
```

解码时 `block.Unwrap` 先校验长度和包装层，再把恢复出的内部算法号交给注册表；禁止嵌套包装算法。

When decoded, `block.Unwrap` first verifies the length and layer of packaging before handing over the restored internal algorithm to the registration form; it prohibits embedded packaging algorithms.

<a id="6-解码和区间读取"></a>

## 6. 解码和区间读取 / Decoding and inter-division reading

```text
codec.DecodeInt16SamplesRange(payload, algo, total, start, end)
  -> registry.DecodeInt16Range
     -> 若 algo 是块包装：block.Unwrap
     -> 根据内部 wire.Algo 查找解码函数
     -> 解码相交段并裁剪区间

codec.DecodeInt32SamplesRange
  -> registry.DecodeInt32Range
  -> 同样的解包、分派和范围裁剪
```

`DecodeInt16Samples` 和 `DecodeInt32Samples` 只是把区间设为整个 chunk。注册表集中维护算法号与解码器的对应关系，新算法必须先注册才能被公共解码入口识别。

`DecodeInt16Samples` and `DecodeInt32Samples` simply set the area as a whole chunk. The registration form focuses on maintaining a correspondence between algorithms and decodors, and new algorithms must be registered before they can be identified by public decoded access points.

<a id="7-浮点bundle-与共享模型"></a>

## 7. 浮点、Bundle 与共享模型 / Floating point, Bundle and shared model

浮点数据根据入口参数走三类路径：精确整数化后复用整数 PCM 编码、Gorilla XOR，或 Raw；启用有损策略时则进入 DWT、DCT、微伏量化等对应编码器。解码依据算法号恢复，并在有损路径使用保存的量化参数。

Floating point data follow three types of paths according to the entry parameters: accurately integer, re-enacting the integer PCM code, Gorilla XOR or Raw; when a detrimental strategy is activated, they enter corresponding encoders such as DWT, DCT, Microvolt Quantification. Decoding is restored on the basis of an algorithm and uses the quantified parameters saved on the impairment path.

多通道 Bundle 的主链为：

Multichannel Bundle's main chain is:

```text
EncodeAdaptiveBundleInt16 / EncodeAdaptiveBundleInt24
  -> 汇总各通道画像和通道相关性
  -> 估算 Multi-channel Rice、Graph Rice、FLAC 等布局
  -> chooseBundle
     -> 编码估算优胜者
     -> 失败或估算偏差大时尝试挑战者
     -> 校验 maxEncodedBytes 预算
  -> 返回 BundleEncoding
```

Shared Huffman 先从训练帧建立模型，再用同一模型编码后续帧；模型序列化结果与帧 payload 分离。解码必须取得匹配的模型标识和模型数据。

Shared Huffman builds a model from the training frame, then encodes the following frame with the same model; the results of the serialization of the model are separated from the frame payload. Decoding requires matching model identification and model data.

<a id="8-质量评估"></a>

## 8. 质量评估 / 8. Quality assessment

```text
codec.EEGQuality(original, reconstructed, sampleRate)
  -> 计算误差、SNR、相关性
  -> 计算 EEG 频段功率偏差
  -> 返回 SignalQuality
```

该入口只比较原始与重建信号，不参与编码算法选择。

The portal only compares raw and reconstructed signals and does not participate in coding algorithm selection.

<a id="9-c-abi-辅助边界"></a>

## 9. C ABI 辅助边界 / 9. CABI Supplementary Boundary

`pkg/codec/cabi.go` 提供面向 C ABI 包装层复用的参数解析、算法号转换、错误文本和缓冲区辅助函数。它不导出数据库或文件格式能力，也不负责生成动态库入口；真正的外部绑定层应调用这里的辅助能力和 `pkg/codec` 公共 API。

`pkg/codec/cabi.go` provides parameter resolution, algorithm conversion, error text and buffer zone auxiliary functions for re-use in CABI packaging. It does not export database or file formatting capabilities, nor is it responsible for generating dynamic library portals; the real external binding layer should call on this support capacity and `pkg/codec` public API.

<a id="10-新增算法时的完整接线"></a>

## 10. 新增算法时的完整接线 / 10. Full connection when adding algorithms

新增算法通常需要同时完成：

New algorithms usually need to be completed at the same time:

1. 在 `pkg/wire` 定义稳定算法号。<br>Defines stabilization algorithm number in `pkg/wire`.
2. 在 `internal/codec/format` 实现编码和解码。<br>Encode and decode in `internal/codec/format`.
3. 在 `internal/codec/registry` 注册解码分派。<br>On `internal/codec/registry` registration decoded assignment.
4. 若进入自适应选择，在 `strategy` 增加画像特征、大小估算、成本和候选编码计划。<br>If you enter a self-adaptation option, add graphic features, size estimations, costs and candidate coding schemes to `strategy`.
5. 补充整段、区间、异常数据、Raw 回退和往返一致性测试。<br>Complement the entire section, inter-sections, unusual data, Raw retreat and round-trip consistency tests.

只有编码器可生成 payload 但注册表不能解码的实现，不算完成接线。

Only encoders can generate payload, but the registration form cannot be decoded and does not count as a completed connection.
