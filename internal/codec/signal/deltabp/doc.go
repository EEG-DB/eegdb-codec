// Package deltabp 实现差分 + 位打包（wire algo 0x01）。
//
// 单段格式：[首值][bitWidth][打包的 delta 位流]
// 长序列用 EDBS 分段（见 segmented.go），每段独立 bit-width，利于随机读与压缩率。
package deltabp
