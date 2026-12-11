package sharedhuffman

import (
	"encoding/binary"
	"hash/crc32"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/require"
)

func fixture(n int) []int32 {
	out := make([]int32, n)
	r := rand.New(rand.NewSource(37))
	for i := range out {
		out[i] = int32(r.Intn(32)*397 - 6000)
	}
	return out
}

func TestRoundTripAndRanges(t *testing.T) {
	for _, bits := range []int{16, 24} {
		for _, n := range []int{1, 2, 127, 128, 129, 4099} {
			values := fixture(n)
			blob, err := Encode(values, bits, 128)
			require.NoError(t, err)
			d, err := Open(blob, bits, n)
			require.NoError(t, err)
			for _, span := range [][2]int{{0, n}, {0, 0}, {n, n}, {n / 3, n * 2 / 3}, {max(0, n-3), n}} {
				got, err := d.DecodeRange(span[0], span[1])
				require.NoError(t, err)
				require.Equal(t, values[span[0]:span[1]], got)
			}
			_, err = d.DecodeRange(-1, n)
			require.Error(t, err)
			_, err = d.DecodeRange(0, n+1)
			require.Error(t, err)
		}
	}
}

func TestModelEscapesAndPCMEdges(t *testing.T) {
	for _, bits := range []int{16, 24} {
		limit := int32(1) << (bits - 1)
		values := make([]int32, 1025)
		for i := range values {
			if i > 300 {
				if i%2 == 0 {
					values[i] = limit - 1
				} else {
					values[i] = -limit
				}
			}
		}
		blob, err := Encode(values, bits, 128)
		require.NoError(t, err)
		d, err := Open(blob, bits, len(values))
		require.NoError(t, err)
		got, err := d.DecodeRange(255, len(values))
		require.NoError(t, err)
		require.Equal(t, values[255:], got)
		m, err := train([]int32{0})
		require.NoError(t, err)
		encoded := m.encode(values)
		parsed, err := parseModel(m.marshal(), bits)
		require.NoError(t, err)
		got, err = parsed.decode(encoded, len(values), bits, 0, len(values))
		require.NoError(t, err)
		require.Equal(t, values, got)
	}
}

func repairCRC(b []byte) {
	binary.LittleEndian.PutUint32(b[len(b)-4:], crc32.ChecksumIEEE(b[:len(b)-4]))
}

func TestRejectMalformedPayload(t *testing.T) {
	values := fixture(4099)
	blob, err := Encode(values, 16, 128)
	require.NoError(t, err)
	for _, cut := range []int{0, 3, 23, len(blob) - 1} {
		_, err := Open(blob[:cut], 16, len(values))
		require.Error(t, err)
	}
	_, err = Open(blob, 24, len(values))
	require.Error(t, err)
	_, err = Open(blob, 16, len(values)+1)
	require.Error(t, err)
	mutations := []func([]byte){
		func(b []byte) { b[5] = 1 },
		func(b []byte) { binary.LittleEndian.PutUint32(b[12:], 0) },
		func(b []byte) { binary.LittleEndian.PutUint32(b[16:], 0xffffffff) },
		func(b []byte) { binary.LittleEndian.PutUint32(b[20:], 0xffffffff) },
		func(b []byte) { b[headerSize] = 2 },
		func(b []byte) { p := headerSize + int(binary.LittleEndian.Uint32(b[20:])); b[p] = byte(0x10) },
		func(b []byte) {
			p := headerSize + int(binary.LittleEndian.Uint32(b[20:]))
			binary.LittleEndian.PutUint32(b[p+8:], 0)
		},
		func(b []byte) {
			p := headerSize + int(binary.LittleEndian.Uint32(b[20:]))
			binary.LittleEndian.PutUint32(b[p+12:], 0xffffffff)
		},
		func(b []byte) {
			p := headerSize + int(binary.LittleEndian.Uint32(b[20:]))
			capacity := binary.LittleEndian.Uint32(b[12:])
			binary.LittleEndian.PutUint32(b[p+4:], capacity+1)
		},
		func(b []byte) {
			p := headerSize + int(binary.LittleEndian.Uint32(b[20:]))
			count := binary.LittleEndian.Uint32(b[p+4:])
			binary.LittleEndian.PutUint32(b[p+4:], count-1)
		},
	}
	for _, mutate := range mutations {
		b := append([]byte(nil), blob...)
		mutate(b)
		repairCRC(b)
		_, err := Open(b, 16, len(values))
		require.Error(t, err)
	}
	b := append([]byte(nil), blob...)
	b[len(b)-5] ^= 1
	_, err = Open(b, 16, len(values))
	require.Error(t, err)
	_, err = Encode([]int32{32768}, 16, 128)
	require.Error(t, err)
	_, err = Encode([]int32{8388608}, 24, 128)
	require.Error(t, err)
	_, err = Encode(values, 16, 0)
	require.Error(t, err)
	_, err = Encode(nil, 16, 128)
	require.Error(t, err)
}

func TestRejectInvalidTreeAndResidual(t *testing.T) {
	_, err := parseModel([]byte{1, 0}, 16)
	require.Error(t, err) // no escape
	tree := []byte{0, 1}
	tree = binary.AppendVarint(tree, escape)
	tree = append(tree, 1)
	tree = binary.AppendVarint(tree, escape)
	_, err = parseModel(tree, 16)
	require.Error(t, err) // duplicate escape
	m, err := train([]int32{0})
	require.NoError(t, err)
	// Single-leaf escape tree: first=32767 followed by literal +1 overflows INT16.
	body := make([]byte, 8)
	binary.LittleEndian.PutUint32(body, 32767)
	binary.LittleEndian.PutUint32(body[4:], 1)
	_, err = m.decode(body, 2, 16, 0, 2)
	require.Error(t, err)
}

func TestSparseDistributionUsesSharedFrames(t *testing.T) {
	values := fixture(16000)
	blob, err := Encode(values, 16, 160)
	require.NoError(t, err)
	d, err := Open(blob, 16, len(values))
	require.NoError(t, err)
	used := 0
	for _, f := range d.frames {
		if f.algo == 0x1D {
			used++
		}
	}
	require.Greater(t, used, len(d.frames)/2)
	require.Less(t, len(blob), len(values)*2*3/4)
}

func TestAdaptiveFrameBoundaries(t *testing.T) {
	values := make([]int32, 500)
	for _, position := range []int{120, 244, 372} {
		values[position] = int32(position * 37)
	}
	m, err := train(values[:64])
	require.NoError(t, err)
	ranges := planFrameRanges(values, m, 16, 128)
	require.Len(t, ranges, 4)
	position, moved := 0, false
	for _, bounds := range ranges {
		require.Equal(t, position, bounds[0])
		require.Greater(t, bounds[1], bounds[0])
		require.LessOrEqual(t, bounds[1]-bounds[0], 128)
		if bounds[1] < len(values) && bounds[1]%128 != 0 {
			moved = true
		}
		position = bounds[1]
	}
	require.Equal(t, len(values), position)
	require.True(t, moved, "expected a residual-driven boundary instead of only fixed multiples")

	blob, err := Encode(values, 16, 128)
	require.NoError(t, err)
	d, err := Open(blob, 16, len(values))
	require.NoError(t, err)
	got, err := d.DecodeRange(95, 345)
	require.NoError(t, err)
	require.Equal(t, values[95:345], got)
	position, moved = 0, false
	for _, frame := range d.frames {
		require.LessOrEqual(t, frame.count, 128)
		position += frame.count
		if position < len(values) && position%128 != 0 {
			moved = true
		}
	}
	require.True(t, moved, "production encoder did not retain its adaptive boundary")
}

func TestReferencedModelRoundTrip(t *testing.T) {
	training := fixture(4096)
	modelBytes, err := TrainModel(training, 16, 2048)
	require.NoError(t, err)
	original, err := train(training[:2048])
	require.NoError(t, err)
	restored, err := parseModel(modelBytes, 16)
	require.NoError(t, err)
	values := fixture(16000)
	require.Equal(t, original.encode(values), restored.encode(values))
	payload, err := EncodeReferenced(values, 16, 640, modelBytes, 17)
	require.NoError(t, err)
	require.Equal(t, "SHR1", string(payload[:4]))
	id, err := ReferencedModelID(payload)
	require.NoError(t, err)
	require.Equal(t, uint32(17), id)
	d, err := OpenReferenced(payload, 16, len(values), modelBytes, 17)
	require.NoError(t, err)
	got, err := d.DecodeRange(319, 9001)
	require.NoError(t, err)
	require.Equal(t, values[319:9001], got)
	_, err = OpenReferenced(payload, 16, len(values), modelBytes, 18)
	require.Error(t, err)
	broken := append([]byte(nil), payload...)
	broken[len(broken)-1] ^= 1
	_, err = OpenReferenced(broken, 16, len(values), modelBytes, 17)
	require.Error(t, err)
	for _, change := range []func([]byte){
		func(b []byte) { binary.LittleEndian.PutUint32(b[12:16], 0) },
		func(b []byte) { binary.LittleEndian.PutUint32(b[16:20], 0xffffffff) },
		func(b []byte) { binary.LittleEndian.PutUint32(b[24+4:24+8], 0) },
		func(b []byte) { binary.LittleEndian.PutUint32(b[24+8:24+12], 0) },
	} {
		invalid := append([]byte(nil), payload...)
		change(invalid)
		repairCRC(invalid)
		_, err = OpenReferenced(invalid, 16, len(values), modelBytes, 17)
		require.Error(t, err)
	}
}

func BenchmarkReferencedRange(b *testing.B) {
	values := fixture(10240)
	modelBytes, err := TrainModel(values, 16, 4096)
	if err != nil {
		b.Fatal(err)
	}
	payload, err := EncodeReferenced(values, 16, 640, modelBytes, 1)
	if err != nil {
		b.Fatal(err)
	}
	parsed, err := ParseReusableModel(modelBytes, 16)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("open-and-range", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			d, err := OpenReferencedWithModel(payload, 16, len(values), parsed, 1)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := d.DecodeRange(639, 799); err != nil {
				b.Fatal(err)
			}
		}
	})
	d, err := OpenReferencedWithModel(payload, 16, len(values), parsed, 1)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("prepared-range", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if _, err := d.DecodeRange(639, 799); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func FuzzSharedHuffmanDecode(f *testing.F) {
	seed, _ := Encode(fixture(128), 16, 32)
	f.Add(seed)
	f.Fuzz(func(t *testing.T, payload []byte) {
		d, err := Open(payload, 16, 128)
		if err != nil {
			return
		}
		_, _ = d.DecodeRange(17, 103)
	})
}

func FuzzReferencedSharedHuffmanDecode(f *testing.F) {
	values := fixture(128)
	modelBytes, _ := TrainModel(values, 16, 64)
	seed, _ := EncodeReferenced(values, 16, 32, modelBytes, 7)
	f.Add(seed)
	f.Fuzz(func(t *testing.T, payload []byte) {
		d, err := OpenReferenced(payload, 16, 128, modelBytes, 7)
		if err != nil {
			return
		}
		_, _ = d.DecodeRange(17, 103)
	})
}

func TestModelEncodedSizeMatchesPayloadWithEscapes(t *testing.T) {
	m, err := train([]int32{0, 1, 0, 2, 0, 1, 0, 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{1, 7, 160, 2049} {
		values := make([]int32, n)
		for i := range values {
			values[i] = int32(i % 11)
			if i%17 == 0 {
				values[i] = int32(i * 12345 % 8000000)
			}
		}
		if got, want := m.encodedSize(values), len(m.encode(values)); got != want {
			t.Fatalf("samples=%d size=%d encoded=%d", n, got, want)
		}
	}
}
