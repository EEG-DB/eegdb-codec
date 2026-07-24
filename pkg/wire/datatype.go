package wire

// DataType is the sample/event type code used by EEGDB wire frames and SSTable chunks.
//
// DataType answers "what should the decoded values be?" while Algo answers
// "which decoder should be used?" A caller must pass both correctly, especially
// through the C ABI / Python client where the output buffer width depends on it.
type DataType uint8

const (
	DataTypeADC_RAW_INT16 DataType = 0x01 // 16-bit ADC / PCM samples
	DataTypeADC_RAW_INT24 DataType = 0x02 // 24-bit PCM stored in int32 host values
	DataTypeFLOAT32       DataType = 0x03
	DataTypeFLOAT64       DataType = 0x04
	DataTypeINT64         DataType = 0x05
	DataTypeEVENT         DataType = 0xFF // discrete event chunks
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
