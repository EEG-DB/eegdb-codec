package wire

// Event 表示 EEGDB 事件 chunk 中的一条离散事件（刺激标注、伪迹标记等）。
type Event struct {
	Onset       int64  // 起始（与上层时间单位约定一致，通常为采样点或微秒）
	Duration    int64  // 持续时长
	ChannelID   uint16 // 关联通道；具体语义由上层定义
	Code        string // 短码 / 类型名
	Description string // 可读描述
}
