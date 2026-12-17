package flac

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"github.com/EEG-DB/eegdb-codec/internal/codec/segment"
	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
	"github.com/mewkiz/flac/meta"
)

const (
	pcmHeaderNumSamples = 0
	pcmHeaderSampleRate = 4
	pcmHeaderSize       = 8
)

// EncodeInt16 compresses mono int16 PCM into an EEGDB FLAC payload.
func EncodeInt16(samples []int16, sampleRate float64) ([]byte, error) {
	return encodePCM(samplesToInt32(samples), 16, sampleRate, len(samples))
}

// EncodeInt24 compresses mono int24 PCM into an EEGDB FLAC payload.
func EncodeInt24(samples []int32, sampleRate float64) ([]byte, error) {
	return encodePCM(samples, 24, sampleRate, len(samples))
}

func encodePCM(samples []int32, bits uint8, sampleRate float64, numSamples int) ([]byte, error) {
	if numSamples == 0 {
		return nil, fmt.Errorf("flac: empty samples")
	}
	rate := uint32(math.Round(sampleRate))
	if rate == 0 {
		rate = 256
	}
	blockSize := uint16(segment.SamplesForRate(sampleRate, segment.DefaultDurationSec))
	if blockSize < 16 {
		blockSize = 16
	}

	info := &meta.StreamInfo{
		BlockSizeMin:  blockSize,
		BlockSizeMax:  blockSize,
		SampleRate:    rate,
		NChannels:     1,
		BitsPerSample: bits,
		NSamples:      uint64(numSamples),
	}

	var stream bytes.Buffer
	enc, err := flac.NewEncoder(&stream, info)
	if err != nil {
		return nil, fmt.Errorf("flac encoder: %w", err)
	}
	enc.EnablePredictionAnalysis(true)

	for offset := 0; offset < numSamples; {
		end := offset + int(blockSize)
		if end > numSamples {
			end = numSamples
		}
		chunk := samples[offset:end]
		f := &frame.Frame{
			Header: frame.Header{
				HasFixedBlockSize: true,
				BlockSize:         uint16(len(chunk)),
				SampleRate:        rate,
				Channels:          frame.ChannelsMono,
				BitsPerSample:     bits,
			},
			Subframes: []*frame.Subframe{{
				SubHeader: frame.SubHeader{Pred: frame.PredVerbatim},
				Samples:   append([]int32(nil), chunk...),
				NSamples:  len(chunk),
			}},
		}
		if err := enc.WriteFrame(f); err != nil {
			return nil, fmt.Errorf("flac write frame: %w", err)
		}
		offset = end
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("flac close: %w", err)
	}

	out := make([]byte, pcmHeaderSize+stream.Len())
	binary.LittleEndian.PutUint32(out[pcmHeaderNumSamples:], uint32(numSamples))
	binary.LittleEndian.PutUint32(out[pcmHeaderSampleRate:], rate)
	copy(out[pcmHeaderSize:], stream.Bytes())
	return out, nil
}

// DecodeInt16Range decompresses samples[start:end) from a mono FLAC payload.
func DecodeInt16Range(wire []byte, numSamples, start, end int) ([]int16, error) {
	raw, err := decodeRange(wire, numSamples, start, end, 16)
	if err != nil {
		return nil, err
	}
	return narrowInt16(raw)
}

// DecodeInt24Range decompresses samples[start:end) from a mono FLAC payload.
func DecodeInt24Range(wire []byte, numSamples, start, end int) ([]int32, error) {
	return decodeRange(wire, numSamples, start, end, 24)
}

func decodeRange(wire []byte, numSamples, start, end int, bits uint8) ([]int32, error) {
	if len(wire) < pcmHeaderSize {
		return nil, fmt.Errorf("flac payload too short: %d bytes", len(wire))
	}
	if numSamples <= 0 {
		return nil, fmt.Errorf("flac: invalid sample count %d", numSamples)
	}
	hdrSamples := int(binary.LittleEndian.Uint32(wire[pcmHeaderNumSamples:]))
	if hdrSamples != numSamples {
		return nil, fmt.Errorf("flac header sample mismatch: %d vs %d", hdrSamples, numSamples)
	}
	if start < 0 || start > end || end > numSamples {
		return nil, fmt.Errorf("invalid range [%d,%d) for %d samples", start, end, numSamples)
	}
	if start == end {
		return []int32{}, nil
	}
	stream, err := flac.New(bytes.NewReader(wire[pcmHeaderSize:]))
	if err != nil {
		return nil, fmt.Errorf("flac open: %w", err)
	}

	if stream.Info.BitsPerSample != bits {
		return nil, fmt.Errorf("flac: expected %d-bit, got %d-bit", bits, stream.Info.BitsPerSample)
	}
	if start == 0 && end == numSamples {
		return decodeRangeFull(stream, numSamples)
	}
	out := make([]int32, 0, end-start)
	pos := 0
	for pos < end {
		f, err := stream.ParseNext()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("flac parse frame: %w", err)
		}
		if f.BitsPerSample != 0 && f.BitsPerSample != stream.Info.BitsPerSample {
			return nil, fmt.Errorf("flac: frame and stream bit depth mismatch")
		}
		if len(f.Subframes) != 1 {
			return nil, fmt.Errorf("flac: expected mono, got %d subframes", len(f.Subframes))
		}
		samples := f.Subframes[0].Samples
		frameLen := len(samples)
		frameEnd := pos + frameLen
		if frameEnd <= start {
			pos = frameEnd
			continue
		}
		if pos >= end {
			break
		}
		localStart := 0
		localEnd := frameLen
		if pos < start {
			localStart = start - pos
		}
		if frameEnd > end {
			localEnd = frameLen - (frameEnd - end)
		}
		out = append(out, samples[localStart:localEnd]...)
		pos = frameEnd
	}
	if len(out) != end-start {
		return nil, fmt.Errorf("flac range decode got %d samples, want %d", len(out), end-start)
	}
	return out, nil
}

func decodeRangeFull(stream *flac.Stream, numSamples int) ([]int32, error) {
	all := make([]int32, 0, numSamples)
	for {
		f, err := stream.ParseNext()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("flac parse frame: %w", err)
		}
		if f.BitsPerSample != 0 && f.BitsPerSample != stream.Info.BitsPerSample {
			return nil, fmt.Errorf("flac: frame and stream bit depth mismatch")
		}
		if len(f.Subframes) != 1 {
			return nil, fmt.Errorf("flac: expected mono, got %d subframes", len(f.Subframes))
		}
		all = append(all, f.Subframes[0].Samples...)
	}
	if len(all) != numSamples {
		return nil, fmt.Errorf("flac decoded %d samples, want %d", len(all), numSamples)
	}
	return all, nil
}

func samplesToInt32(in []int16) []int32 {
	out := make([]int32, len(in))
	for i, v := range in {
		out[i] = int32(v)
	}
	return out
}

func narrowInt16(raw []int32) ([]int16, error) {
	out := make([]int16, len(raw))
	for i, v := range raw {
		if v < math.MinInt16 || v > math.MaxInt16 {
			return nil, fmt.Errorf("flac: sample %d exceeds 16-bit range", i)
		}
		out[i] = int16(v)
	}
	return out, nil
}
