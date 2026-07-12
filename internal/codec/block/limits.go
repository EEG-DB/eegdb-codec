package block

const (
	InnerLenSize = 4
	// MaxInnerSize caps declared inner payload length before allocation.
	MaxInnerSize = 256 << 20
)

func DecodeLimit(numItems, bytesPerItem int) int {
	const framingAllowance = 1 << 20
	if numItems < 0 || bytesPerItem <= 0 || numItems > (MaxInnerSize-framingAllowance)/bytesPerItem {
		return MaxInnerSize
	}
	return numItems*bytesPerItem + framingAllowance
}
