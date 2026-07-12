// Package registry 按 wire.Algo 注册并路由解码器。
//
// 编码侧选算法在 strategy；解码侧只查本包 map，避免巨型 switch。
// register.go 的 init() 把各 signal/format 实现挂到 int16/int32/float/… 表上。
// LZ4/Zstd 条目会先 block.Unwrap，再调内层信号解码。
package registry
