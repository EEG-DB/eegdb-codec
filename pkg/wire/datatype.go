package wire

// DataType 是 EEGDB 线协议与 SSTable 中的采样/事件类型编码。
// C ABI / Python 解码时必须与 algo 配对，才能选对解码器与输出字节宽度。
type DataType uint8

const (
	DataTypeADC_RAW_INT16 DataType = 0x01 // 16-bit ADC / PCM
	DataTypeADC_RAW_INT24 DataType = 0x02 // 24-bit 存为 int32 宿主值
	DataTypeFLOAT32       DataType = 0x03
	DataTypeFLOAT64       DataType = 0x04
	DataTypeINT64         DataType = 0x05
	DataTypeEVENT         DataType = 0xFF // 离散事件 chunk
)

func (d DataType) String() string {
	switch d {
	case DataTypeADC_RAW_INT16:
		return "int16"
	case DataTypeADC_RAW_INT24:
		return "int24"
	case DataTypeFLOAT32:
		return "float32"
	case DataTypeFLOAT64:
		return "float64"
	case DataTypeINT64:
		return "int64"
	case DataTypeEVENT:
		return "event"
	default:
		return "unknown"
	}
}
