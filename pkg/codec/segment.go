package codec

import "github.com/eegdb/eegdb-codec/internal/codec/segment"

// SetSegmentDurationSec 设置 Delta+BitPack 分段时间窗（秒），影响 EDBS 段长。
// 导入/刷盘路径可在编码前调用以覆盖默认 1s。
func SetSegmentDurationSec(sec float64) {
	segment.SetDurationSec(sec)
}
