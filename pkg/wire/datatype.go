package wire

// DataType encodings are part of the EEGDB wire and SSTable format.
type DataType uint8

const (
	DataTypeADC_RAW_INT16 DataType = 0x01
	DataTypeADC_RAW_INT24 DataType = 0x02
	DataTypeFLOAT32       DataType = 0x03
	DataTypeFLOAT64       DataType = 0x04
	DataTypeINT64         DataType = 0x05
	DataTypeEVENT         DataType = 0xFF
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
