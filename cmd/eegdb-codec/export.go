// eegdb-codec 只读 C ABI 共享库入口。
//
// 本包几乎不含业务逻辑：把 C 参数转成 Go slice，调用 pkg/codec，再写回输出缓冲。
// 构建：make codec-shared → bin/libeegdbcodec.so（或 .dylib/.dll）
//
// 导出符号：
//   - EEGDBCodecVersion
//   - EEGDBCodecPayloadVersion
//   - EEGDBCodecAlgoSupported
//   - EEGDBCodecDecode
package main

/*
#include <stdint.h>
*/
import "C"

import (
	"unsafe"

	pkgcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
)

//export EEGDBCodecVersion
func EEGDBCodecVersion() C.uint32_t {
	return C.uint32_t(pkgcodec.CABIVersion)
}

//export EEGDBCodecPayloadVersion
func EEGDBCodecPayloadVersion() C.uint32_t {
	return C.uint32_t(pkgcodec.PayloadVersion)
}

//export EEGDBCodecAlgoSupported
func EEGDBCodecAlgoSupported(dataType C.uint8_t, algo C.uint8_t) C.int {
	if pkgcodec.CABISupported(wire.DataType(dataType), wire.Algo(algo)) {
		return 1
	}
	return 0
}

//export EEGDBCodecDecode
// 将 payload 解压到 output；成功返回 CABI_OK，*outputLen 为写出字节数。
// 缓冲不够时返回 CABIErrOutputTooSmall，仍写入所需长度到 *outputLen。
func EEGDBCodecDecode(dataType C.uint8_t, algo C.uint8_t, numSamples C.int, input unsafe.Pointer, inputLen C.int, output unsafe.Pointer, outputCap C.int, outputLen *C.int) C.int {
	if numSamples < 0 || inputLen < 0 || outputCap < 0 || outputLen == nil {
		return C.int(pkgcodec.CABIErrInvalidArgument)
	}
	if inputLen > 0 && input == nil {
		return C.int(pkgcodec.CABIErrInvalidArgument)
	}
	if outputCap > 0 && output == nil {
		return C.int(pkgcodec.CABIErrInvalidArgument)
	}

	var payload []byte
	if inputLen > 0 {
		payload = C.GoBytes(input, inputLen)
	}

	raw, code, _ := pkgcodec.DecodeRaw(
		wire.DataType(dataType),
		wire.Algo(algo),
		int(numSamples),
		payload,
	)
	if code != pkgcodec.CABI_OK {
		return C.int(code)
	}

	*outputLen = C.int(len(raw))
	if len(raw) > int(outputCap) {
		return C.int(pkgcodec.CABIErrOutputTooSmall)
	}
	if len(raw) > 0 {
		out := unsafe.Slice((*byte)(output), len(raw))
		copy(out, raw)
	}
	return C.int(pkgcodec.CABI_OK)
}

func main() {}
