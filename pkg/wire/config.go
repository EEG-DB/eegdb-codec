package wire

// DefaultSegmentDurationSec 是分段编解码的默认时间窗（秒）。
// 实际段长 ≈ sampleRate × 本值；用于 Delta+BitPack 的 EDBS 分段，
// 避免整段一个大跳变把 bit-width 撑宽。
const DefaultSegmentDurationSec = 1.0
