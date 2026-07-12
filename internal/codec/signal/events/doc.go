// Package events 实现事件 chunk 的字典编码与原始编码（wire algo 0x04 / 0x00）。
//
// Code/Description 进共享字典，重复字符串只存索引，可再套 LZ4/Zstd。
package events
