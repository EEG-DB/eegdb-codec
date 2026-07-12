// Package gorilla 实现 Facebook Gorilla 风格的浮点 XOR 压缩（wire algo 0x03）。
//
// 相邻采样 XOR 后按前导/尾随零压缩；时间序列缓慢变化时压缩率很高。
package gorilla
