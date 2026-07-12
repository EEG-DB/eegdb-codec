// Package framebp 实现整帧位打包（wire algo 0x05）。
//
// 存 base=min(samples) 与相对偏移的 bit-pack，适合值域较窄的 int32 块。
package framebp
