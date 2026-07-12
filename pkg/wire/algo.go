package wire

// Algo 标识 EEGDB 线协议上的压缩算法。
// 编码产物与 chunk 元数据一起存储；解码时按此字节路由到对应实现。
//
// 分层约定：
//   - 0x01–0x05、0x17–0x1A：信号/业务层算法
//   - 0x10–0x11：二级块压缩（包在信号层 payload 外）
//   - 0x12–0x14：自包含格式容器（FLAC / WavPack / 多通道 FLAC）
//   - 0x15–0x16：变换有损
type Algo uint8

const (
	AlgoNone             Algo = 0x00 // 未压缩 / 透传
	AlgoDeltaBitPack     Algo = 0x01 // 差分 + 位打包（PCM 常用）
	AlgoDeltaOfDeltaS8b  Algo = 0x02 // 二阶差分 + Simple8b（int64）
	AlgoGorillaXOR       Algo = 0x03 // 浮点 XOR 压缩
	AlgoRLE              Algo = 0x04 // 事件字典/RLE
	AlgoFrameBitPack     Algo = 0x05 // 按帧位打包（int32）
	AlgoLZ4              Algo = 0x10 // 块层：LZ4 包裹内层信号 payload
	AlgoZstd             Algo = 0x11 // 块层：Zstd 包裹
	AlgoFLAC             Algo = 0x12 // 单通道 FLAC PCM
	AlgoWavPack          Algo = 0x13 // 单通道 WavPack PCM
	AlgoMultiChannelFLAC Algo = 0x14 // 多通道 FLAC bundle（MCFB）
	AlgoDWTLossy         Algo = 0x15 // 小波有损
	AlgoDCTLossy         Algo = 0x16 // DCT 有损
	AlgoPredictiveRice   Algo = 0x17 // 预测 + Rice
	AlgoMultiChannelRice Algo = 0x18 // 多通道 Rice bundle
	AlgoGraphRice        Algo = 0x19 // 图结构通道 Rice
	AlgoUVQuantize       Algo = 0x1A // 浮点按 µV 步长量化 → int16/int24 PCM
)

func (a Algo) String() string {
	switch a {
	case AlgoNone:
		return "none"
	case AlgoDeltaBitPack:
		return "delta-bitpack"
	case AlgoDeltaOfDeltaS8b:
		return "delta-of-delta-s8b"
	case AlgoGorillaXOR:
		return "gorilla-xor"
	case AlgoRLE:
		return "rle"
	case AlgoFrameBitPack:
		return "frame-bitpack"
	case AlgoLZ4:
		return "lz4"
	case AlgoZstd:
		return "zstd"
	case AlgoFLAC:
		return "flac"
	case AlgoWavPack:
		return "wavpack"
	case AlgoMultiChannelFLAC:
		return "multi-channel-flac"
	case AlgoDWTLossy:
		return "dwt-lossy"
	case AlgoDCTLossy:
		return "dct-lossy"
	case AlgoPredictiveRice:
		return "predictive-rice"
	case AlgoMultiChannelRice:
		return "multi-channel-rice"
	case AlgoGraphRice:
		return "graph-rice"
	case AlgoUVQuantize:
		return "uv-quantize"
	default:
		return "unknown"
	}
}
