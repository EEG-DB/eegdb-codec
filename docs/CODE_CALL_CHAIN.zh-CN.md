# eegdb-codec 代码调用链导读

`eegdb-codec` 是 EEGDB 的独立编解码库。它只关心“给定一段采样和算法配置，编码成 bytes；给定 bytes 和算法号，解码回采样”。数据库、HTTP、TCP 都在 EEGDB 主仓库里。

## 1. 对外入口

```text
调用方
  -> pkg/codec
      -> EncodeInt16Samples / EncodeInt16SamplesWithCodec
      -> DecodeInt16Samples / DecodeInt16SamplesRange
      -> EncodeInt32Samples / EncodeInt32SamplesWithCodec
      -> DecodeInt32Samples / DecodeInt32SamplesRange
```

`pkg/codec` 是稳定 API。调用方不应该直接依赖 `internal/codec/...`，因为 internal 包是实现细节。

## 2. int16/int24 编码链条

```text
pkg/codec.EncodeInt16SamplesWithCodec
  -> internal/codec/strategy.EncodeInt16
      -> 根据 BlockCodec 生成候选编码
          -> deltabp.EncodeSegmentedInt16
          -> block.Wrap(..., LZ4/Zstd)
          -> rice.EncodePredictiveRiceInt16
          -> flac.EncodeInt16
          -> wavpack.EncodeInt16
      -> pickSmallestCandidate
  -> 返回 payload + algo
```

int24 在 Go 中用 `int32` 承载，调用链与 int16 类似：

```text
pkg/codec.EncodeInt32SamplesWithCodec
  -> strategy.EncodeInt32
      -> deltabp.EncodeSegmentedInt32
      -> rice.EncodePredictiveRiceInt32
      -> flac.EncodeInt24
      -> wavpack.EncodeInt24
```

调用方必须把 `algo` 和 `payload` 一起保存。`payload` 本身通常不携带完整算法含义，解码时依赖 `algo` 路由。

## 3. 解码链条

```text
pkg/codec.DecodeInt16SamplesRange
  -> internal/codec/registry.DecodeInt16Range
      -> 按 wire.Algo 查 decoder map
      -> 具体 decoder
          -> deltabp.DecodeSegmentedInt16Range
          -> block.Unwrap + deltabp.DecodeSegmentedInt16Range
          -> rice.DecodePredictiveRiceInt16Range
          -> flac.DecodeInt16Range
          -> wavpack.DecodeInt16Range
```

`Decode*Range` 是给数据库随机读窗口用的。它尽量只返回 `[start,end)` 范围的数据，避免查询一个小窗口时把整个 chunk 都暴露给上层。

## 4. 算法号和数据类型

```text
pkg/wire/datatype.go
  -> DataTypeADC_RAW_INT16
  -> DataTypeADC_RAW_INT24
  -> DataTypeFLOAT32 / FLOAT64
  -> DataTypeINT64
  -> DataTypeEVENT

pkg/wire/algo.go
  -> AlgoDeltaBitPack
  -> AlgoLZ4 / AlgoZstd
  -> AlgoFLAC / AlgoWavPack
  -> AlgoPredictiveRice
  -> AlgoMultiChannelFLAC / AlgoMultiChannelRice / AlgoGraphRice
  -> AlgoDWTLossy / AlgoDCTLossy / AlgoUVQuantize
```

`DataType` 决定“解出来是什么类型”，`Algo` 决定“用哪个算法解”。两者必须匹配。

## 5. BlockCodec 与自适应策略

`BlockCodec` 不是最终写入的 `algo`，它是“编码策略选择”：

```text
BlockCodecLZ4
  -> signal codec 先编码
  -> 再用 LZ4 包一层
  -> 最终 algo 通常是 AlgoLZ4

BlockCodecZstd
  -> signal codec 先编码
  -> 再用 Zstd 包一层
  -> 最终 algo 通常是 AlgoZstd

BlockCodecFLAC / BlockCodecWavPack
  -> 直接走格式编码
  -> 最终 algo 是 AlgoFLAC / AlgoWavPack

BlockCodecFast
  -> 只使用低成本候选，Delta 的块层固定使用 LZ4

BlockCodecBalanced
  -> 根据体积收益与编码成本选择候选

BlockCodecSmallest
  -> 以最小 payload 为目标选择候选
```

## 6. 分段编码

Delta+BitPack 这类算法会把长信号按采样率切段：

```text
segment.SamplesForRate(sampleRate)
  -> deltabp.EncodeSegmented*
      -> 每段独立编码
      -> 段头记录必要元数据
```

这样做的目的：

- 长记录不会变成一个巨大的不可随机访问 payload。
- 查询某个时间窗时，可以少解码不相关段。
- 不同采样率的数据能自然得到接近固定秒数的段长。

## 7. C ABI / Python 绑定链条

```text
cmd/eegdb-codec
  -> //export 导出 C ABI
  -> pkg/codec/cabi.go
      -> DecodeSamples
      -> pkg/codec.Decode*
      -> registry
```

Python 客户端本地解码压缩批量数据时，会通过这个 C ABI 进入 Go codec。常量由 `pkg/wire/manifest.go` 暴露，用来生成 Python/C 侧一致的 `DT_*` 和 `ALGO_*`。

## 8. 新增算法时要改哪里

1. 在 `pkg/wire/algo.go` 增加算法号。
2. 在 `internal/codec/...` 实现 encode/decode。
3. 在 `internal/codec/registry/register.go` 注册解码器。
4. 在 `internal/codec/strategy/pcm.go` 或对应 strategy 里加入编码候选。
5. 在 `pkg/wire/manifest.go` 暴露常量。
6. 添加 roundtrip/range/边界测试。
