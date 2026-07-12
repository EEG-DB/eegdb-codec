// Package block 对信号层 payload 做二级块压缩（LZ4 / Zstd）。
//
// 典型路径：DeltaBitPack/Gorilla/Rice 先产出 inner，再 Wrap 尝试块压缩。
// 若压缩后不更短则保留原信号 algo；更短则 wire algo 变为 0x10/0x11。
// Unwrap 在解码时按块 algo 还原 inner，再交给信号层解码器。
package block
