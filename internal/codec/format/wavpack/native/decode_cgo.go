//go:build cgo

package native

/*
#cgo CFLAGS: -I${SRCDIR} -std=c99 -O2 -D_GNU_SOURCE
#include <stdlib.h>
#include "wavpack.h"
*/
import "C"

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"unsafe"
)

// DecodeMonoPCM unpacks a mono WavPack stream (tiny-encoder / raw blocks) to signed samples.
// bits is 16 or 24; returned values are sign-extended int32 samples.
func DecodeMonoPCM(data []byte, version int16, numSamples int, bits int) ([]int32, error) {
	return DecodeMonoPCMRange(data, version, numSamples, bits, 0, numSamples)
}

// DecodeMonoPCMRange unpacks only [start,end) samples without allocating the full chunk.
func DecodeMonoPCMRange(data []byte, version int16, numSamples, bits, start, end int) ([]int32, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("wavpack: empty payload")
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("wavpack: invalid sample count %d", numSamples)
	}
	if start < 0 || start > end || end > numSamples {
		return nil, fmt.Errorf("invalid range [%d,%d) for %d samples", start, end, numSamples)
	}
	if start == end {
		return []int32{}, nil
	}

	// The native decoder reports checksum failures at the end of each block.
	// Finish the block containing end-1 even for a short range request.
	verifyEnd, err := blockEnd(data, end, numSamples)
	if err != nil {
		return nil, err
	}
	var pin runtime.Pinner
	pin.Pin(&data[0])
	defer pin.Unpin()
	errBuf := (*C.char)(C.calloc(80, 1))
	defer C.free(unsafe.Pointer(errBuf))

	mainPtr := unsafe.Pointer(&data[0])
	wpc := C.WavpackOpenRawDecoder(
		mainPtr, C.int32_t(len(data)),
		nil, 0,
		C.int16_t(version),
		errBuf,
		C.OPEN_STREAMING,
		0,
	)
	if wpc == nil {
		return nil, fmt.Errorf("wavpack open: %s", C.GoString(errBuf))
	}
	defer C.WavpackCloseFile(wpc)

	gotBits := int(C.WavpackGetBitsPerSample(wpc))
	if gotBits != bits {
		return nil, fmt.Errorf("wavpack: expected %d-bit, got %d-bit", bits, gotBits)
	}
	if int(C.WavpackGetNumChannels(wpc)) != 1 {
		return nil, fmt.Errorf("wavpack: expected mono, got %d channels", int(C.WavpackGetNumChannels(wpc)))
	}

	want := end - start
	out := make([]int32, 0, want)
	pos := 0
	buf := make([]C.int32_t, 4096)
	for pos < verifyEnd {
		req := C.uint32_t(len(buf))
		remain := verifyEnd - pos
		if int(req) > remain {
			req = C.uint32_t(remain)
		}
		n := C.WavpackUnpackSamples(wpc, &buf[0], req)
		if n == 0 {
			return nil, fmt.Errorf("wavpack: unpack stalled at sample %d", pos)
		}
		for i := C.uint32_t(0); i < n; i++ {
			if pos >= start && pos < end {
				out = append(out, int32(buf[i]))
			}
			pos++
		}
	}
	if failures := C.WavpackGetNumErrors(wpc); failures != 0 {
		return nil, fmt.Errorf("wavpack: %d block decode or checksum errors", failures)
	}
	if len(out) != want {
		return nil, fmt.Errorf("wavpack range decode got %d samples, want %d", len(out), want)
	}
	return out, nil
}

// EEGDB encodes mono audio with a 32-byte WavPack header per block.
func blockEnd(data []byte, end, total int) (int, error) {
	if len(data) > math.MaxInt32 {
		return 0, fmt.Errorf("wavpack: payload too large")
	}
	pos := 0
	for pos < end {
		if len(data) < 32 || string(data[:4]) != "wvpk" {
			return 0, fmt.Errorf("wavpack: invalid block header at sample %d", pos)
		}
		size := int64(binary.LittleEndian.Uint32(data[4:])) + 8
		count := int64(binary.LittleEndian.Uint32(data[20:]))
		if size < 32 || size > int64(len(data)) || count > int64(total-pos) {
			return 0, fmt.Errorf("wavpack: invalid block size or sample count at sample %d", pos)
		}
		pos += int(count)
		data = data[size:]
	}
	return pos, nil
}
