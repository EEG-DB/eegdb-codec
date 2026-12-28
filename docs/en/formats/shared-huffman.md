# Shared Huffman payloads

[Documentation](../../../README.en.md#documentation) · [Formats](README.md) · [简体中文](../../zh-CN/formats/shared-huffman.md)

Use SHF1 for a standalone payload. Keep the dictionary with SHR1 blocks and resolve the model ID before decoding.

## Choosing a model

SHF1 is self-contained. SHR1 puts a nonzero model ID at offset 20 and resolves it through a verified container dictionary such as Storage’s SMD1. Use a reference-aware reader for SHR1. INT24 uses the int32 decoding API. The example assumes at least 481 samples. Check each error. Fewer than four frames use the ordinary policy. Otherwise select SHF1 only when the full payload including metadata is smaller. A reusable SHF1 reader owns a validated copy, keeps the parsed model and supports concurrent ranges.

## Go example

```go
options := codec.SharedHuffmanOptions{
    FrameSamples: 160, // maximum one-second decode span at 160 Hz
    SampleRate: 160,
    SegmentDurationSec: 1,
    BlockCodec: codec.BlockCodecSmallest,
}
payload, algo, err := codec.EncodeInt16SharedHuffman(samples, options)
if err != nil { panic(err) }
decoded, err := codec.DecodeInt16SamplesRange(payload, algo, len(samples), 159, 481)
if err != nil { panic(err) }
if len(decoded) != 322 { panic("unexpected range length") }
```

For repeated SHF1 reads, instantiate `codec.NewSharedHuffmanReader` with the original payload, type and count. Opening checks the full payload. `ReadRange` returns int32 values for both PCM widths.

## Frame layout

Fixed-width values are little-endian. Offsets start at the payload and reserved fields are zero. Maximums are 1,048,576 samples, 65,536 frames and 65,536 samples per frame. Directory entries point to contiguous nonempty bodies between the directory and CRC. Counts must sum to the total. A body can be raw, Delta BitPack, Predictive Rice or shared Huffman.

### SHF1

| Offset | Size | Field |
| ---: | ---: | --- |
| 0 | 4 | ASCII `SHF1` |
| 4 | 1 | PCM bits: 16 or 24 |
| 5 | 3 | Reserved zero |
| 8 | 4 | Total sample count |
| 12 | 4 | Maximum frame sample capacity |
| 16 | 4 | Actual frame count |
| 20 | 4 | Model byte length |
| 24 | variable | Serialized model |
| next | 16 × frame count | Frame directory |
| next | variable | Frame bodies, in directory order |
| last | 4 | IEEE CRC32 of all preceding bytes |

### Frame directory

| Offset in entry | Size | Field |
| ---: | ---: | --- |
| 0 | 1 | Frame algorithm |
| 1 | 3 | Reserved zero |
| 4 | 4 | Frame sample count |
| 8 | 4 | Body offset |
| 12 | 4 | Body length |

### Model serialization

Serialize the model in preorder. Zero introduces two subtrees and one introduces a signed varint leaf. First differences are unique and the escape symbol 2147483647 is mandatory. Limits are 4096 leaves, depth 32, 32 KiB of model and 16 MiB of payload. A shared frame starts with an int32 sample followed by differences. Left and right map to zero and one, least significant bit first. Escape introduces an int32 difference. Only final-byte zero padding is allowed.

## Benchmarks

```bash
python3 scripts/benchmark.py --output /tmp/codec-shared \
  --filter '^BenchmarkCodec/.*/shared-huffman' --count 5
python3 scripts/benchmark.py --input /data/recording.edf \
  --output /tmp/codec-shared-edf --filter '^BenchmarkCodec/.*/shared-huffman' --count 5
```
