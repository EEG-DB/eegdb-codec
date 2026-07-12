// Package wire 定义 EEGDB 线协议常量与事件类型。
//
// 本包是 Go / Python / C ABI 的唯一真源：算法 ID、数据类型、默认分段时长等
// 都在这里维护。修改后请执行 `make gen`，以同步生成：
//   - python/eegdb_codec/_constants.py
//   - api/generated_wire.h
//   - api/eegdb_codec.h
//
// 约束：本包零外部依赖，可被任意层安全 import。
package wire

//go:generate go run ../../gen/constants
