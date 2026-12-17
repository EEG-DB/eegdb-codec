package columnar

import (
	"encoding/binary"
	"github.com/EEG-DB/eegdb-codec/internal/codec/block"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/stretchr/testify/require"
	"math/rand"
	"testing"
)

func TestDiscreteAndFramesRoundTrip(t *testing.T) {
	for _, sampleBits := range []int{16, 24} {
		for _, n := range []int{1, 7, 25, 250, 2049, 6000} {
			for _, shape := range []int{0, 1, 2, 3} {
				values := make([]int32, n)
				rng := rand.New(rand.NewSource(19))
				for i := range values {
					switch shape {
					case 0:
						values[i] = -7
					case 1:
						values[i] = int32(i/100%3-1) * 100
					case 2:
						values[i] = int32(rng.Intn(11) - 5)
					case 3:
						values[i] = int32(rng.Intn(1<<sampleBits) - (1 << (sampleBits - 1)))
					}
				}
				payload, err := Encode(values, sampleBits, 250, true)
				require.NoError(t, err)
				for _, span := range [][2]int{{0, n}, {n / 3, n - n/4}, {n, n}} {
					got, err := Decode(payload, n, span[0], span[1], sampleBits)
					require.NoError(t, err)
					require.Equal(t, values[span[0]:span[1]], got)
				}
				for cut := 0; cut < len(payload); cut++ {
					if cut > 32 && cut < len(payload)-3 {
						continue
					}
					_, err := Decode(payload[:cut], n, 0, n, sampleBits)
					require.Error(t, err)
				}
			}
		}
	}
}
func TestBothShuffleFormatsAndRangeIsolation(t *testing.T) {
	values := make([]int32, 519)
	for i := range values {
		values[i] = int32(i*77%60000 - 30000)
	}
	for _, planes := range []bool{false, true} {
		mode := byte(2)
		if planes {
			mode = 3
		}
		payload := []byte{1, mode, 0, 1}
		for lo := 0; lo < len(values); lo += 256 {
			transformed := shuffle(values[lo:min(lo+256, len(values))], 24, planes)
			compressed, algo, err := block.Wrap(transformed, wire.AlgoColumnar, block.BlockCodecZstd)
			require.NoError(t, err)
			// Force a valid compressed wrapper even if the transform does not save bytes.
			if algo != wire.AlgoZstd {
				compressed = append([]byte{byte(wire.AlgoColumnar)}, make([]byte, 4)...)
				binary.LittleEndian.PutUint32(compressed[1:], uint32(len(transformed)))
				compressed = append(compressed, block.CompressZstdRaw(transformed)...)
			}
			payload = binary.AppendUvarint(payload, uint64(len(compressed))<<1)
			payload = append(payload, compressed...)
		}
		got, err := Decode24(payload, len(values), 249, 519)
		require.NoError(t, err)
		require.Equal(t, values[249:519], got)
		broken := append([]byte(nil), payload...)
		_, used := binary.Uvarint(broken[4:])
		offset := 4 + used
		binary.LittleEndian.PutUint32(broken[offset+1:], 1<<30)
		_, err = Decode24(broken, len(values), 0, 1)
		require.Error(t, err)
	}
}
func TestDiscreteRejectsGeneralWaveforms(t *testing.T) {
	values := make([]int16, 1000)
	for i := range values {
		values[i] = int16(i)
	}
	_, ok := Discrete(values)
	require.False(t, ok)
	_, err := Encode([]int32{1 << 24}, 24, 250, true)
	require.Error(t, err)
	for _, bad := range [][]byte{{1, 0, 0, 0}, {1, 1, 17}, {1, 1, 1, 0, 1}, {1, 3, 0, 0}, {1, 3, 0, 1, 0xff}} {
		_, err := Decode24(bad, 25, 0, 25)
		require.Error(t, err)
	}
}

func TestCompressedContentCannotExceedFrameBudget(t *testing.T) {
	// The outer wrapper claims one 256-sample INT24 frame, but the Zstd
	// stream expands to much more. Reject it at the decoder capacity limit.
	wrapped := []byte{byte(wire.AlgoColumnar), 0, 3, 0, 0}
	wrapped = append(wrapped, block.CompressZstdRaw(make([]byte, 1<<18))...)
	payload := []byte{1, 2, 0, 1}
	payload = binary.AppendUvarint(payload, uint64(len(wrapped))<<1)
	payload = append(payload, wrapped...)
	_, err := Decode24(payload, 256, 0, 1)
	require.Error(t, err)
}

func TestDictionaryRandomAccessAndSkippedIndexValidation(t *testing.T) {
	const n = 256
	for size := 2; size <= 16; size++ {
		values := make([]int16, n)
		for i := range values {
			values[i] = int16(i % size)
		}
		data, ok := Discrete(values)
		require.True(t, ok)
		require.Equal(t, byte(1), data[1])
		for _, pos := range []int{0, 1, 2, 3, 7, 13, 255} {
			got, err := Decode16(data, n, pos, pos+1)
			require.NoError(t, err)
			require.Equal(t, values[pos:pos+1], got)
		}
		if size&(size-1) != 0 {
			data[len(data)-1] = 255
			_, err := Decode16(data, n, 0, 1)
			require.ErrorContains(t, err, "invalid columnar dictionary index")
		}
	}
}
