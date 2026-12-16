package lpcrice

import (
	"bytes"
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
)

func TestDirectInt16RangeOverflowAndOwnership(t *testing.T) {
	for _, index := range []int{0, 73} {
		for _, bad := range []int32{-32769, 32768} {
			x := make([]int32, 512)
			x[index] = bad
			payload, err := EncodeInt32(x)
			require.NoError(t, err)
			_, err = DecodeInt16Range(payload, len(x), index, index+1)
			require.Error(t, err)
			// Out-of-range values preceding the result stay full-precision
			// history. Only requested samples are narrowed to INT16.
			got, err := DecodeInt16Range(payload, len(x), index+1, index+20)
			require.NoError(t, err)
			require.Equal(t, make([]int16, 19), got)
			got[0] = 1
			again, err := DecodeInt16Range(payload, len(x), index+1, index+20)
			require.NoError(t, err)
			require.Equal(t, int16(0), again[0])
			wide, err := DecodeInt32Range(payload, len(x), 0, len(x))
			require.NoError(t, err)
			require.Equal(t, x, wide)
		}
	}
}

func TestPackedRiceMatchesOriginalWriter(t *testing.T) {
	for k := uint8(0); k <= 31; k++ {
		for n := 0; n <= 96; n++ {
			var ref bitWriter
			values := make([]uint64, n)
			for i := range values {
				values[i] = (uint64(i%13) << k) | (uint64(31*i+17) & ((1 << k) - 1))
				writeRice(&ref, values[i], k)
			}
			expected := ref.bytes()
			actual := make([]byte, len(expected))
			packRice(actual, values, k)
			require.True(t, bytes.Equal(expected, actual), "k=%d n=%d", k, n)
		}
	}
}

func TestCachedInt16ConcurrentEncoding(t *testing.T) {
	for _, n := range []int{1, 257, 4096, 5139, 20000} {
		x := make([]int16, n)
		y := make([]int32, n)
		for i := range x {
			x[i] = int16(i*i + 13*i)
			y[i] = int32(x[i])
		}
		initial, err := PrepareInt16Smallest(x)
		require.NoError(t, err)
		plan := initial.Plan()
		wide, err := prepareWithPlan(y, 16, plan)
		require.NoError(t, err)
		expected := wide.Encode()
		var wg sync.WaitGroup
		for w := 0; w < 8; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				cached, err := PrepareInt16WithPlan(x, plan)
				if err != nil {
					t.Error(err)
					return
				}
				b := cached.Encode()
				if cached.EncodedSize() != len(expected) || !bytes.Equal(b, expected) {
					t.Errorf("cached bytes differ for %d samples", n)
					return
				}
				b[0] ^= 255
				if !bytes.Equal(cached.Encode(), expected) {
					t.Error("cached encoding aliases a caller buffer")
				}
			}()
		}
		wg.Wait()
	}
}

// Original byte writer retained as an independent bitstream reference.
func writeRice(writer *bitWriter, value uint64, k uint8) {
	quotient := value >> k
	writer.writeZeros(quotient)
	writer.writeBits(1, 1)
	writer.writeBits(value, k)
}

type bitWriter struct {
	buffer  []byte
	current byte
	used    uint8
}

func (writer *bitWriter) write(value bool) {
	if value {
		writer.current |= 1 << writer.used
	}
	writer.used++
	if writer.used == 8 {
		writer.buffer = append(writer.buffer, writer.current)
		writer.current, writer.used = 0, 0
	}
}

func (writer *bitWriter) writeZeros(count uint64) {
	if writer.used != 0 {
		fill := min(count, uint64(8-writer.used))
		writer.used += uint8(fill)
		count -= fill
		if writer.used == 8 {
			writer.buffer = append(writer.buffer, writer.current)
			writer.current, writer.used = 0, 0
		}
	}
	if bytes := count / 8; bytes > 0 {
		writer.buffer = append(writer.buffer, make([]byte, int(bytes))...)
		count -= bytes * 8
	}
	writer.used += uint8(count)
}

func (writer *bitWriter) writeBits(value uint64, count uint8) {
	for count > 0 {
		bits := min(count, 8-writer.used)
		mask := uint64(1<<bits) - 1
		writer.current |= byte(value&mask) << writer.used
		writer.used += bits
		value >>= bits
		count -= bits
		if writer.used == 8 {
			writer.buffer = append(writer.buffer, writer.current)
			writer.current, writer.used = 0, 0
		}
	}
}

func (writer *bitWriter) bytes() []byte {
	if writer.used == 0 {
		return writer.buffer
	}
	return append(writer.buffer, writer.current)
}
