// Package codec 是 EEGDB 编解码的对外公开 API。
//
// 角色：
//   - 对调用方提供 Encode*/Decode* 入口（PCM、浮点、事件、有损、多通道等）
//   - 编码委托 internal/codec/strategy 或具体实现；解码委托 registry
//   - cabi.go 实现只读 C ABI 逻辑，由 cmd/eegdb-codec 以 //export 导出
//
// 实现细节不在本包：算法在 internal/codec/{signal,format,block,segment}。
// 线协议常量见 pkg/wire。
//
// 典型调用：
//
//	payload, algo, err := codec.EncodeInt16Samples(samples)
//	out, err := codec.DecodeInt16Samples(payload, algo, len(samples))
package codec
