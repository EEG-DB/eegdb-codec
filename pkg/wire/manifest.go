package wire

// NamedConstant pairs a generated export name with a wire value.
type NamedConstant struct {
	Name  string
	Value uint8
}

// DataTypeConstants returns data types for code generation.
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

// AlgoConstants returns algorithms exposed to Python/C for read codec bindings.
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
	}
}
