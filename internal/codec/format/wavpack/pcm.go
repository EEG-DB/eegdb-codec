package wavpack

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/EEG-DB/eegdb-codec/internal/codec/format/wavpack/native"
	"github.com/EEG-DB/eegdb-codec/internal/codec/format/wavpack/wvencode"
)

const (
	wvpHeaderNumSamples    = 0
	wvpHeaderSampleRate    = 4
	wvpHeaderBitsPerSample = 8
	wvpHeaderStreamVersion = 12
	wvpHeaderSize          = 16
)

const wvStreamVersion = 0x405 // wvencode.CUR_STREAM_VERS

// EncodeInt16 compresses mono int16 PCM into an EEGDB WavPack payload.
func EncodeInt16(samples []int16, sampleRate float64) ([]byte, error) {
	return encodePCM(samplesToInt32(samples), 16, sampleRate)
}

// EncodeInt24 compresses mono int24 PCM into an EEGDB WavPack payload.
func EncodeInt24(samples []int32, sampleRate float64) ([]byte, error) {
	return encodePCM(samples, 24, sampleRate)
}

func encodePCM(samples []int32, bits int, sampleRate float64) ([]byte, error) {
	n := len(samples)
	if n == 0 {
		return nil, fmt.Errorf("wavpack: empty samples")
	}
	rate := uint(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	bytesPerSample := (bits + 7) / 8

	var stream bytes.Buffer
	wpc := &wvencode.WavpackContext{Outfile: &stream}
	cfg := &wvencode.WavpackConfig{
		Bits_per_sample:  bits,
		Bytes_per_sample: bytesPerSample,
		Num_channels:     1,
		Sample_rate:      rate,
		Flags:            wvencode.CONFIG_VERY_HIGH_FLAG,
	}
	if wvencode.WavpackSetConfiguration(wpc, cfg, uint(n)) == wvencode.FALSE {
		return nil, fmt.Errorf("wavpack config: %s", wvencode.WavpackGetErrorMessage(wpc))
	}
	if wvencode.WavpackPackInit(wpc) == wvencode.FALSE {
		return nil, fmt.Errorf("wavpack init: %s", wvencode.WavpackGetErrorMessage(wpc))
	}

	buf := int32ToWavPackBuffer(samples, bytesPerSample)
	const chunk = 4096
	for offset := 0; offset < n; {
		end := offset + chunk
		if end > n {
			end = n
		}
		count := uint(end - offset)
		wpc.Byte_idx = 0
		if wvencode.WavpackPackSamples(wpc, buf[offset:end], count) == wvencode.FALSE {
			return nil, fmt.Errorf("wavpack pack: %s", wvencode.WavpackGetErrorMessage(wpc))
		}
		offset = end
	}
	if wvencode.WavpackFlushSamples(wpc) == wvencode.FALSE {
		return nil, fmt.Errorf("wavpack flush: %s", wvencode.WavpackGetErrorMessage(wpc))
	}
	raw := stream.Bytes()

	out := make([]byte, wvpHeaderSize+len(raw))
	binary.LittleEndian.PutUint32(out[wvpHeaderNumSamples:], uint32(n))
	binary.LittleEndian.PutUint32(out[wvpHeaderSampleRate:], uint32(rate))
	binary.LittleEndian.PutUint32(out[wvpHeaderBitsPerSample:], uint32(bits))
	binary.LittleEndian.PutUint32(out[wvpHeaderStreamVersion:], uint32(wvStreamVersion))
	copy(out[wvpHeaderSize:], raw)
	return out, nil
}

// DecodeInt16Range decompresses samples[start:end) from a mono WavPack payload.
func DecodeInt16Range(wire []byte, numSamples, start, end int) ([]int16, error) {
	raw, bits, _, err := DecodeRange(wire, numSamples, start, end)
	if err != nil {
		return nil, err
	}
	if bits != 16 {
		return nil, fmt.Errorf("wavpack: expected 16-bit payload, got %d", bits)
	}
	out := make([]int16, len(raw))
	for i, v := range raw {
		out[i] = int16(v)
	}
	return out, nil
}

// DecodeInt24Range decompresses samples[start:end) from a mono WavPack payload.
func DecodeInt24Range(wire []byte, numSamples, start, end int) ([]int32, error) {
	raw, _, _, err := DecodeRange(wire, numSamples, start, end)
	return raw, err
}

// DecodeRange decompresses samples[start:end) and returns bit depth and stream version.
func DecodeRange(wire []byte, numSamples, start, end int) ([]int32, int, int16, error) {
	if len(wire) < wvpHeaderSize {
		return nil, 0, 0, fmt.Errorf("wavpack payload too short: %d bytes", len(wire))
	}
	hdrSamples := int(binary.LittleEndian.Uint32(wire[wvpHeaderNumSamples:]))
	if hdrSamples != numSamples {
		return nil, 0, 0, fmt.Errorf("wavpack header sample mismatch: %d vs %d", hdrSamples, numSamples)
	}
	bits := int(binary.LittleEndian.Uint32(wire[wvpHeaderBitsPerSample:]))
	version := int16(binary.LittleEndian.Uint32(wire[wvpHeaderStreamVersion:]))
	data := wire[wvpHeaderSize:]

	all, err := native.DecodeMonoPCMRange(data, version, numSamples, bits, start, end)
	if err != nil {
		return nil, 0, 0, err
	}
	return all, bits, version, nil
}

func samplesToInt32(in []int16) []int32 {
	out := make([]int32, len(in))
	for i, v := range in {
		out[i] = int32(v)
	}
	return out
}

func int32ToWavPackBuffer(samples []int32, bytesPerSample int) []int {
	out := make([]int, len(samples))
	for i, v := range samples {
		switch bytesPerSample {
		case 2:
			out[i] = int(int16(v))
		case 3:
			// The encoder accepts sign-extended PCM, not packed unsigned bytes.
			out[i] = int(v)
		default:
			out[i] = int(v)
		}
	}
	return out
}
