package adaptivepcm

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/deltabp"
	"github.com/EEG-DB/eegdb-codec/internal/codec/signal/rice"
	"github.com/stretchr/testify/require"
)

func TestAdaptiveInt16RoundTripAndRange(t *testing.T) {
	samples := make([]int16, 5000)
	for i := range samples {
		samples[i] = int16(math.Round(1000 * math.Sin(float64(i)*0.013)))
		if i%997 == 0 {
			samples[i] = 30000
		}
	}
	payload, err := EncodeInt16(samples, 512)
	require.NoError(t, err)
	got, err := DecodeInt16Range(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, got)
	part, err := DecodeInt16Range(payload, len(samples), 731, 2444)
	require.NoError(t, err)
	require.Equal(t, samples[731:2444], part)
}

func TestAdaptiveInt32RoundTripAndRange(t *testing.T) {
	samples := make([]int32, 4100)
	for i := range samples {
		samples[i] = int32(i*3 + i%17)
		if i%701 == 0 {
			samples[i] = 8_000_000
		}
	}
	payload, err := EncodeInt32(samples, 300)
	require.NoError(t, err)
	got, err := DecodeInt32Range(payload, len(samples), 0, len(samples))
	require.NoError(t, err)
	require.Equal(t, samples, got)
	part, err := DecodeInt32Range(payload, len(samples), 99, 3001)
	require.NoError(t, err)
	require.Equal(t, samples[99:3001], part)
}

func TestPatchedBitPackSparseExceptions(t *testing.T) {
	samples := make([]int32, 512)
	for i := 1; i < len(samples); i++ {
		samples[i] = samples[i-1] + int32(i%3-1)
	}
	samples[200] += 500000
	samples[201] -= 500000
	payload := encodePatched(samples, analyzePatched(samples, 25))
	got := make([]int32, len(samples))
	err := decodePatchedInto(got, payload, len(samples), 0)
	require.NoError(t, err)
	require.Equal(t, samples, got)
}

func TestFrameSizeEstimatesMatchEncodedPayloads(t *testing.T) {
	values16 := make([]int16, 512)
	values32 := make([]int32, 512)
	for index := range values16 {
		values16[index] = int16(index/8 + index%5)
		values32[index] = int32(values16[index]) * 64
	}
	delta16, err := deltabp.DeltaBitPackCompress(values16)
	require.NoError(t, err)
	patch16 := analyzePatched(values16, 17)
	require.Equal(t, len(delta16), patch16.deltaSize(len(values16), 2))
	require.Equal(t, len(encodePatched(values16, patch16)), patch16.size)

	delta32, err := deltabp.DeltaBitPackCompressInt32(values32)
	require.NoError(t, err)
	patch32 := analyzePatched(values32, 25)
	require.Equal(t, len(delta32), patch32.deltaSize(len(values32), 4))
	require.Equal(t, len(encodePatched(values32, patch32)), patch32.size)
}

func TestBasicFrameRangeDecodesIntoFinalOutput(t *testing.T) {
	x := make([]int16, 512)
	for i := range x {
		x[i] = int16(i%8 - i/8)
	}
	x[123], x[355] = 30000, -30000
	delta, err := deltabp.DeltaBitPackCompress(x)
	require.NoError(t, err)
	stream, err := rice.EncodePredictiveRiceInt16(x)
	require.NoError(t, err)
	patch := encodePatched(x, analyzePatched(x, 17))
	data := newContainer(magic16, 3*len(x), 3)
	for _, frame := range []frameCandidate{{frameDelta, delta}, {frameRice, stream}, {framePatched, patch}} {
		data = appendFrame(data, frame, len(x))
	}
	want := append(append(append([]int16{}, x...), x...), x...)
	for _, span := range [][2]int{{10, 20}, {512, 512}, {507, 519}, {1021, 1533}, {1260, 1521}, {0, len(want)}} {
		got, err := DecodeInt16Range(data, len(want), span[0], span[1])
		require.NoError(t, err)
		require.Equal(t, want[span[0]:span[1]], got)
	}
	// Corruption in a later exception is still checked on a short read.
	require.Greater(t, int(binary.LittleEndian.Uint16(patch[6:8])), 1)
	binary.LittleEndian.PutUint16(data[len(data)-6:], 0)
	_, err = DecodeInt16Range(data, len(want), 1024, 1025)
	require.Error(t, err)
}

func TestPatchedBitWidths(t *testing.T) {
	for width := 0; width <= 31; width++ {
		data := make([]byte, (67*width+7)/8)
		mask := (uint64(1) << width) - 1
		for i := 0; i < 67; i++ {
			writeBits(data, i*width, width, uint64(i*1234567))
		}
		for i := 0; i < 67; i++ {
			require.Equal(t, uint64(i*1234567)&mask, readBits(data, i*width, width))
		}
	}
}
