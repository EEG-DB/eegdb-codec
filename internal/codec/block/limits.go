package block

const (
	HeaderSize = 5 // inner algo (u8) + uncompressed inner length (u32 LE)
	// MaxInnerSize 限制声明的内层长度，防压缩炸弹分配过大内存。
	MaxInnerSize = 256 << 20
)

// DecodeLimit 按采样数估算合理的 maxInnerLen（含少量 framing 余量）。
func DecodeLimit(numItems, bytesPerItem int) int {
	const framingAllowance = 1 << 20
	if numItems < 0 || bytesPerItem <= 0 || numItems > (MaxInnerSize-framingAllowance)/bytesPerItem {
		return MaxInnerSize
	}
	return numItems*bytesPerItem + framingAllowance
}

// A sub-sample duration produces one seed per segment. Include the
// four-byte sample count as well as the seed and bit width.
func DeltaLimit(n int, int16Samples bool) int {
	if int16Samples {
		return DecodeLimit(n, 7)
	}
	return DecodeLimit(n, 9)
}
