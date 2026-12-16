package wire

// NamedConstant 将生成到 C 的导出名与线协议数值配对。
// gen/constants 读取这些列表写出 _constants.py 与头文件。
type NamedConstant struct {
	Name  string
	Value uint8
}

// DataTypeConstants 返回需同步到绑定层的数据类型常量。
func DataTypeConstants() []NamedConstant {
	return []NamedConstant{
		{"DT_INT16", uint8(DataTypeADC_RAW_INT16)},
		{"DT_INT24", uint8(DataTypeADC_RAW_INT24)},
		{"DT_FLOAT32", uint8(DataTypeFLOAT32)},
		{"DT_FLOAT64", uint8(DataTypeFLOAT64)},
		{"DT_INT64", uint8(DataTypeINT64)},
		{"DT_EVENT", uint8(DataTypeEVENT)},
	}
}

// AlgoConstants 返回暴露给 C 只读绑定的算法常量。
func AlgoConstants() []NamedConstant {
	return []NamedConstant{
		{"ALGO_NONE", uint8(AlgoNone)},
		{"ALGO_DELTA_BITPACK", uint8(AlgoDeltaBitPack)},
		{"ALGO_DELTA_OF_DELTA_S8B", uint8(AlgoDeltaOfDeltaS8b)},
		{"ALGO_GORILLA_XOR", uint8(AlgoGorillaXOR)},
		{"ALGO_FRAME_BITPACK", uint8(AlgoFrameBitPack)},
		{"ALGO_LZ4", uint8(AlgoLZ4)},
		{"ALGO_ZSTD", uint8(AlgoZstd)},
		{"ALGO_FLAC", uint8(AlgoFLAC)},
		{"ALGO_WAVPACK", uint8(AlgoWavPack)},
		{"ALGO_DWT_LOSSY", uint8(AlgoDWTLossy)},
		{"ALGO_DCT_LOSSY", uint8(AlgoDCTLossy)},
		{"ALGO_PREDICTIVE_RICE", uint8(AlgoPredictiveRice)},
		{"ALGO_UV_QUANTIZE", uint8(AlgoUVQuantize)},
		{"ALGO_ADAPTIVE_PCM", uint8(AlgoAdaptivePCM)},
		{"ALGO_LPC_RICE", uint8(AlgoLPCRice)},
		{"ALGO_SHARED_HUFFMAN", uint8(AlgoSharedHuffman)},
		{"ALGO_COLUMNAR", uint8(AlgoColumnar)},
		{"ALGO_RANS", uint8(AlgoRANS)},
	}
}
