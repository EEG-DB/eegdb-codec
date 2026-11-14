# SHF1 shared-model PCM

`wire.AlgoSharedHuffman = 0x1D` identifies a **self-contained** INT16/INT24
payload. It is not the experimental HXA1 archive. A chunk contains one shared
model, an indexed directory of independently decodable frames, and a checksum.
No model lookup in another SSTable/chunk is needed. Ordinary encoding defaults
are unchanged; writers explicitly enable this candidate.

Container formats may separately use `SHR1`/`AlgoSharedHuffmanRef` (0x1E).
SHR1 omits the model tree and carries a nonzero model ID at header offset 20;
the enclosing container must supply and integrity-check that model. It is not
registered with the context-free codec decoder. `eegdb-storage` persists these
models in its `SMD1` extended-metadata dictionary. SHF1 itself remains fully
self-contained.
The dictionary model is parsed once. SHR1 range readers validate their own CRC
and directory directly against the original payload, then decode only the
intersecting frames; no temporary SHF1 payload is constructed.

## Public Go API

```go
options := codec.SharedHuffmanOptions{
    FrameSamples: 160, // maximum one-second decode span at 160 Hz
    SampleRate: 160,
    SegmentDurationSec: 1,
    BlockCodec: codec.BlockCodecSmallest,
}
payload, algo, err := codec.EncodeInt16SharedHuffman(samples, options)
// Persist both payload and algo; algo may be an ordinary fallback.
decoded, err := codec.DecodeInt16SamplesRange(payload, algo, len(samples), 159, 481)
```

INT24 uses `EncodeInt24SharedHuffman` and ordinary `DecodeInt32Samples*`.
Chunks shorter than four frames use the ordinary policy directly. Larger chunks
compare full SHF1 size, including model, directory and CRC, against that policy;
only a strict reduction selects SHF1. At most 1,048,576 samples per payload,
65,536 samples per frame and 65,536 frames are allowed. `FrameSamples` is a
maximum, not a requirement that every frame have the same length.

For repeated ranges when `algo == wire.AlgoSharedHuffman`:

```go
reader, err := codec.NewSharedHuffmanReader(payload, wire.DataTypeADC_RAW_INT16, len(samples))
values, err := reader.ReadRange(159, 481) // int32 values for either PCM domain
```

The reader owns a copy, validates once and retains the parsed model. It is safe
for concurrent range reads. Ordinary Decode calls validate and parse on each
call. Range reads decode only intersecting frames (including the predictor
prefix inside those frames); they do not reconstruct preceding frames. Opening
a reader hashes the whole payload for integrity, so it is not an I/O index API.

## Wire layout, version 1

All fixed-width integers are little endian. Offsets are relative to payload
start. Unused/reserved bytes must be zero.

| Offset | Size | Field |
|---:|---:|---|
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

Each directory entry:

| Offset in entry | Size | Field |
|---:|---:|---|
| 0 | 1 | Frame algorithm |
| 1 | 3 | Reserved zero |
| 4 | 4 | Frame sample count |
| 8 | 4 | Body offset |
| 12 | 4 | Body length |

Body spans must be contiguous, nonempty and nonoverlapping, start immediately
after the directory, and end immediately before the CRC. Every count is in
`[1, capacity]`, and their sum must equal the total sample count. This accepts
legacy equal-capacity SHF1 and adaptive variable-length frames. Only raw (0x00), direct
DeltaBitPack (0x01), PredictiveRice (0x17) and shared Huffman (0x1D) are allowed.
The last identifier denotes a frame body, not a recursively embedded SHF1
container. Wrappers/nested containers are forbidden.

The model is a binary tree in preorder: byte `0` is an internal node followed
by left and right trees; byte `1` is a leaf followed by a Go `encoding/binary`
signed varint (ZigZag + base-128). Leaves contain signed first differences;
2,147,483,647 is the escape symbol. It is always present. Symbols must be
unique and differences lie strictly between `-2^bits` and `2^bits`. Bounds:
4,096 leaves, code depth at most 32, model at most 32 KiB, payload at most
16 MiB. The parser rejects unconsumed model bytes.

A shared Huffman frame begins with an int32 first sample, then encoded
differences. Tree left/right edges correspond to 0/1; bits are packed least
significant bit first in each byte. Escape is followed by a signed int32
literal difference, also least significant bit first. Reconstructed values
must remain within the declared PCM domain. There is no bit for a single-leaf
tree. The encoded bit count is implicit in the sample count; only zero padding
to the final byte is permitted, with no trailing bytes.

The encoder trains on the first `max(1,min(N/4,32*frameSamples,32768))` samples.
It retains the 4,095 most frequent differences; remaining training frequency
is assigned to escape (with one initial pseudo-count). Ties use ascending
symbol order. Each frame compares Huffman against raw/Delta/Rice by exact
bytes. Frame boundary candidates include a regular quarter-capacity grid and
the most expensive residual transition in each grid interval. A bounded
dynamic program minimizes estimated directory, warmup, byte-padding and
Huffman/raw costs subject to the maximum capacity; selected ranges then use
the exact four-codec comparison. This encoder policy may evolve while
preserving the decoder format.

## Storage integration and rollout

`eegdb-storage` accepts the new algorithm for INT16/INT24 chunk reads. The
internal SSTable writer exposes `EnableSharedHuffman(frameDurationSec)` before
writing any blocks, and EDF import exposes the public `Options.ImportSharedHuffman`
flag (false by default). Use adaptive lossless import compression; fixed FLAC,
fixed wrappers and lossy import are rejected for this option. The importer
uses a four-second maximum frame span within its existing 10/30/60-second
windows; actual SHF1 frame boundaries are selected automatically. It does not
buffer multiple WriteBlock calls or change realtime flush/compaction policy.
The existing bundle layer still compares complete scalar payloads with bundle
payloads after shared encoding. Writer comparison also retains an already
smaller cached scalar result; this currently duplicates some baseline work.

Deploy updated Go/C/Python/storage readers before enabling any writer. No
SSTable layout or C function signature changes are required, but older readers
do not understand algorithm 0x1D. Regenerate C/Python constants with `make gen`
and rebuild native libraries/wheels. Publish codec first, then update the
storage module's pinned codec version before releasing storage. Local paired
tests use a Go workspace; the published dependency is intentionally not
changed to an unpublished/nonexistent version.

Do not reuse the experimental HXA1 throughput or reduction percentages as
SHF1 release claims. Formal real-data results and commands are recorded in
[`SHARED_HUFFMAN_RESULTS.md`](archive/SHARED_HUFFMAN_RESULTS.md).

## Validation status

Codec package/full-suite tests, race-tested concurrent prepared reads, about
197,000 fuzz executions in a three-second bounded run, generated C/Python
constants, native shared-library build and Python/native INT16/INT24 fixture
decoding passed. Storage SSTable/domain/import suites and new public import
option tests passed using the paired local workspace.

The broader storage short suite still has
`TestDBImport32Channels512HzCompressionRatio` failing its 8% synthetic-file
size threshold with ordinary default import (the new option is false). The
same threshold fails on clean HEAD snapshots of both repositories: raw ratio
0.08022 against `<0.08`; current local sources produce 0.11409 after the prior
Balanced strategy changes. This acceptance issue is not hidden or relaxed by
the new tests and must be resolved separately before an unrestricted release.
