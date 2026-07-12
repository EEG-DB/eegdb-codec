package block

const (
	InnerLenSize = 4 // 块层头：小端 u32，声明解压后内层长度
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
