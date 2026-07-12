// Package flac 用 FLAC 容器编码/解码单通道 PCM，以及多通道 MCFB bundle。
//
// 单通道：自包含 FLAC 流 + 小头（采样数/采样率）。
// 多通道：MCFB 头索引各通道 FLAC payload（wire algo 0x14）。
package flac
