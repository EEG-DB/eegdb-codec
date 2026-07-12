// Package wavpack 提供 WavPack PCM 编解码（wire algo 0x13）。
//
// 编码：纯 Go 的 wvencode 子包。
// 解码：CGO 绑定 native/ 下的 WavPack C 源码（open_raw / unpack）。
package wavpack
