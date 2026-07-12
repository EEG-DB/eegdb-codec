package segment

import "fmt"

// Magic 标识分段 Delta+BitPack 载荷（EDBS = EEG Delta Bitpack Segmented）。
const Magic = "EDBS"

// IsDeltaPayload 判断是否为 EDBS 分段头（而非单段裸 deltabp blob）。
func IsDeltaPayload(data []byte) bool {
	return len(data) >= 8 && string(data[:4]) == Magic
}

// Int16DeltaBlobLen 计算一段 int16 deltabp blob 的字节长度（用于扫描 EDBS）。
func Int16DeltaBlobLen(blob []byte, numSamples int) (int, error) {
	if numSamples <= 0 {
		return 0, fmt.Errorf("invalid segment samples: %d", numSamples)
	}
	if numSamples == 1 {
		if len(blob) < 3 {
			return 0, fmt.Errorf("int16 deltabp too short for 1 sample")
		}
		return 3, nil
	}
	if len(blob) < 3 {
		return 0, fmt.Errorf("int16 deltabp header too short")
	}
	bitWidth := blob[2]
	packedBits := uint64(bitWidth) * uint64(numSamples-1)
	packedLen := int((packedBits + 7) / 8)
	return 3 + packedLen, nil
}

// Int32DeltaBlobLen 计算一段 int32 deltabp blob 的字节长度（用于扫描 EDBS）。
func Int32DeltaBlobLen(blob []byte, numSamples int) (int, error) {
	if numSamples <= 0 {
		return 0, fmt.Errorf("invalid segment samples: %d", numSamples)
	}
	if numSamples == 1 {
		if len(blob) < 5 {
			return 0, fmt.Errorf("int32 deltabp too short for 1 sample")
		}
		return 5, nil
	}
	if len(blob) < 5 {
		return 0, fmt.Errorf("int32 deltabp header too short")
	}
	bitWidth := blob[4]
	packedBits := uint64(bitWidth) * uint64(numSamples-1)
	packedLen := int((packedBits + 7) / 8)
	return 5 + packedLen, nil
}
