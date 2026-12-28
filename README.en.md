# EEGDB Codec

[简体中文](README.md) · [Quick start](#quick-start) · [Documentation](#documentation)

**EEGDB Codec encodes and decodes EEG, MEG and other multichannel physiological signals.** Compress typed samples into bytes, retain the selected algorithm ID and decode the entire block or a sample range. Integrate directly into an acquisition tool or custom container, or use it through EEGDB Storage.

[Go API](pkg/codec) · [C decoder](api/eegdb_codec.h) · [Algorithm IDs](docs/en/formats/README.md) · [Benchmarks](docs/en/benchmarks/README.md)

## Why signal type matters

In a quiet stretch of EEG, adjacent samples may be close. Keeping a starting value and packing the changes can take fewer bits than storing each original integer. A transient, flatline or burst of noise can change that tradeoff.

For example, `[1000, 1002, 1001, 1003]` can be represented by a start of `1000` and differences `[2, -1, 2]`. Real payloads also carry framing overhead. A short block may retain raw values.

## Features

- Choose representations such as differences, prediction residuals and floating-point XOR by signal type.
- Select a codec for one block or retain selection history by channel across a stream.
- Evaluate joint coding of related channels including the cost of their descriptors.
- Decode ranges in original sample coordinates and resolve external models when needed.
- Encode and decode samples and events in Go. Decode supported numeric payloads from C.

## Input types

| Input | ID | Container | Notes |
| --- | --- | --- | --- |
| INT16 | 0x01 | int16 | Signed 16-bit digital samples |
| INT24 | 0x02 | int32 | Valid range −8388608 to 8388607 |
| FLOAT32 | 0x03 | float32 | Single precision |
| FLOAT64 | 0x04 | float64 | Double precision |
| INT64 | 0x05 | int64 | Integer sequences |
| Events | 0xFF | Go | Use the event API |

## Architecture

```mermaid
flowchart LR
    A[Typed samples] --> S[Candidate selection]
    S --> P[Payload]
    S --> I[Algorithm ID]
    P --> B[Caller block index]
    I --> B
    M[Type and sample count] --> B
    B --> D[Decoder dispatch]
    D --> F[Full block]
    D --> R[Sample range]
```

The caller defines channels, time coordinates and block boundaries and builds the file index. Codec operates on supplied samples and payloads. Use [EEGDB Storage](https://github.com/EEG-DB/eegdb-storage) to manage whole recordings, gaps and labels.

## Algorithms

| Family | Representation |
| --- | --- |
| Delta + BitPack | Store an initial sample and packed differences per segment |
| Predictive Rice / LPC Rice | Predict from prior samples and encode residuals |
| Gorilla XOR | Exploit common bits in adjacent floats |
| FLAC / WavPack | Compress integer PCM waveforms |
| LZ4 / Zstd | Wrap an inner payload with its algorithm and length |
| Shared Huffman | Share one symbol model across frames |

<a id="ap16-archive"></a>

### INT16 archives

For INT16 blocks of at least 256 samples, `smallest` can evaluate AP16 frames. Type 4 uses reversible integer wavelet lifting. Type 5 predicts first differences adaptively. Predictors reset at frame boundaries. See [selection and frame types](docs/en/algorithms/README.md).

### Lossless checks and lossy experiments

Compare every original sample after a lossless round trip. Explicit lossy APIs offer DWT, DCT and voltage quantization. Check length, sample rate and units before comparing RMSE, maximum absolute error and band power changes.

## Choosing a policy

| Policy | Goal | Measure first |
| --- | --- | --- |
| fast | Encoding speed | Processing time under continuous input |
| balanced | Size and time | Bytes and read/write cost on typical recordings |
| smallest | Compact payloads | Archive size and extra computation |

A policy guides selection. An algorithm ID records the result. Two blocks using the same policy may have different IDs. Pass each ID to the decoder without replaying selection.

## Scalar and joint coding

Independent blocks simplify scheduling. Establish a baseline by encoding channels separately, then compare with the complete bundle including descriptors. Measure extraction of a single channel if that is the common query.

## Dynamic windows

Call `MeasureSignalTile` per channel on a common timeline. Aggregate changes and estimated bytes with `WindowEvidence`. The caller decides whether to cut at a boundary suggested by `RecommendBoundary`. See [strategies](docs/en/strategies/README.md) for validation.

## Shared models

`SHF1` embeds its dictionary for standalone use. `SHR1` references a container-managed model shared across blocks. Copy the model and its ID with referenced blocks. Include dictionary cost in size comparisons. [Layout and examples](docs/en/formats/shared-huffman.md)

<a id="go-quick-start"></a>

## Quick start

Use Go 1.25 and a C compiler for CGO. Create a demo project in an empty directory.

```bash
go mod init example.com/eegdb-codec-demo
go get github.com/EEG-DB/eegdb-codec/pkg/codec
```

Save this program as `main.go` and run `CGO_ENABLED=1 go run .`.

<!-- run -->
```go
package main

import (
    "fmt"
    "log"
    "slices"

    "github.com/EEG-DB/eegdb-codec/pkg/codec"
)

func main() {
    samples := []int16{1, -2, 3}
    payload, algo, err := codec.EncodeInt16Samples(samples)
    if err != nil {
        log.Fatal(err)
    }
    decoded, err := codec.DecodeInt16Samples(payload, algo, len(samples))
    if err != nil || !slices.Equal(decoded, samples) {
        log.Fatalf("round trip failed: %v", err)
    }
    fmt.Println(decoded)
}
```

Expect `[1 -2 3]`. For persistent storage, retain the [block metadata](docs/en/concepts/README.md).

## Range decoding and measurement

Replace `main.go` with this example. Generate 30 seconds of a periodic ramp at 256 Hz, encode it three ways and read the second second using `[256,512)`. The input has 7,680 INT16 samples or 15,360 bytes.

<!-- run -->
```go
package main

import (
    "fmt"
    "log"
    "slices"

    "github.com/EEG-DB/eegdb-codec/pkg/codec"
)

func main() {
    samples := make([]int16, 30*256)
    for j := range samples {
        samples[j] = int16(j%256 - 128)
    }
    for _, policy := range []codec.BlockCodec{
        codec.BlockCodecFast,
        codec.BlockCodecBalanced,
        codec.BlockCodecSmallest,
    } {
        data, id, err := codec.EncodeInt16SamplesWithCodec(samples, policy, 256, 1)
        if err != nil {
            log.Fatal(err)
        }
        part, err := codec.DecodeInt16SamplesRange(data, id, len(samples), 256, 512)
        if err != nil || !slices.Equal(part, samples[256:512]) {
            log.Fatalf("range mismatch: %v", err)
        }
        fmt.Printf("%s algo=%d bytes=%d range=%d\n", policy, id, len(data), len(part))
    }
}
```

Each row should show `range=256`. Divide 15,360 by `bytes` for the payload ratio on this input. The ramp makes offsets easy to verify. Use representative recordings to evaluate compression.

### Synthetic measurements

These results use the repository’s `eeg-int16` benchmark fixture. Each block contains 8,192 samples at 512 Hz or 16,384 raw bytes. Range decoding returns 512 samples. The ramp above uses a different input.

| Policy | Payload bytes | Algorithm ID | Encode μs | Full decode μs | One-second read μs |
| --- | ---: | ---: | ---: | ---: | ---: |
| fast | 9,320 | 0x01 | 21.181 | 15.751 | 1.534 |
| balanced | 5,415 | 0x1C | 380.123 | 71.039 | 12.913 |
| smallest | 5,415 | 0x1C | 521.600 | 72.721 | 12.453 |

Both `balanced` and `smallest` selected LPC Rice for this block. The wider search took longer to encode and produced the same payload size. Other inputs can lead to different choices.

Measured on Linux amd64, AMD Ryzen 5 9600X, Go 1.25.0 at revision `6a3eeb2`. Times are medians of five runs using one Go scheduler processor.

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkCodec$/^eeg-int16$/^(fast|balanced|smallest)$' -benchtime=100ms -count=5 -cpu=1
```

### Reproduce benchmarks

Run a correctness smoke check at the repository root. Use [repeated measurements and real inputs](docs/en/benchmarks/README.md) for comparisons.

```bash
go test ./test/bench -run '^$' -bench '^BenchmarkCodec' -benchtime=1x -cpu=1
```

Report encoding, full decoding, range decoding and heap allocations separately. Payload bytes exclude EDB indexes, SQLite, network frames and source headers.

<a id="c-decoder"></a>

## Choosing a Go API

| Task | Entry point | Keep available |
| --- | --- | --- |
| Integer block | `EncodeInt16SamplesWithCodec` | Rate, segment duration and policy |
| Streaming | `NewAdaptiveSelector` | Stable channel keys |
| Range read | `DecodeInt16SamplesRange` | Original count and local bounds |
| Repeated SHF1 reads | `NewSharedHuffmanReader` | Validated model and directory |
| Lossy evaluation | `EEGQuality` | Aligned source and reconstructed samples in the same units |

[Go API and source](docs/en/reference/go.md) · [Call paths](docs/en/internals/README.md)

## C decoder ABI

Run `make codec-shared` at the project root. Libraries go to `bin/`. Keep [eegdb_codec.h](api/eegdb_codec.h) and [generated_wire.h](api/generated_wire.h) together.

1. Check `EEGDBCodecVersion()` for ABI 2 and `EEGDBCodecPayloadVersion()` for payload version 1.
2. Check the type and algorithm pair with `EEGDBCodecAlgoSupported`.
3. Call `EEGDBCodecDecode`. For status 3 resize the buffer to the byte count in `outputLen` and retry.

## Format compatibility

Track ABI compatibility separately from payload version, sample type, count, actual algorithm and byte boundaries. Before upgrading, verify full, partial and invalid reads against stored fixtures. See the [algorithm table](docs/en/formats/README.md).
### Writing a custom container

Keep the following logical fields for independently stored blocks. Choose the byte layout in the container format.

```text
channel_id, start_index, sample_count
data_type, payload_version, algorithm_id
payload_offset, payload_length
```

1. Locate intersecting blocks by channel and sample range. Validate byte lengths against the file.
2. Subtract the block start to obtain local indices. Compute bounds independently for each intersecting block.
3. Restore global positions and preserve gaps. Bundles and model references require the additional metadata described above.

[Cross-block example](docs/en/tutorials/README.md) · [Range boundaries](docs/en/decode/README.md)

## Documentation

| Section | What you can do |
| --- | --- |
| [Get started](docs/en/get-started/README.md) | Install and verify a round trip |
| [Concepts](docs/en/concepts/README.md) | Relate samples, payloads and containers |
| [Encode](docs/en/encode/README.md) | Prepare scalar and multichannel inputs |
| [Decode](docs/en/decode/README.md) | Decode a block or a range |
| [Algorithms](docs/en/algorithms/README.md) | Explore prediction, residuals, bundles and models |
| [Strategies](docs/en/strategies/README.md) | Select policies, estimate sizes and cut windows |
| [Formats](docs/en/formats/README.md) | Inspect algorithm IDs and binary layouts |
| [Reference](docs/en/reference/README.md) | Look up Go entry points and the C ABI |
| [Tutorials](docs/en/tutorials/README.md) | Build a random access block index |
| [Internals](docs/en/internals/README.md) | Trace dispatch and validation |
| [Benchmarks](docs/en/benchmarks/README.md) | Measure compression, range reads and selection |

## EEGDB ecosystem

| Project | Use |
| --- | --- |
| [Codec](https://github.com/EEG-DB/eegdb-codec) | Encode and decode signal blocks |
| [Storage](https://github.com/EEG-DB/eegdb-storage) | Embed a local database |
| [Server](https://github.com/EEG-DB/eeg-db) | Share multiple databases over the network |
| [Studio](https://github.com/EEG-DB/eegdb-studio) | Import files, review waveforms and score recordings |

## Development and testing

```bash
go test ./...
make codec-shared
python3 scripts/check_docs.py --examples
```

[Call paths](docs/en/internals/README.md) · [Compatibility](docs/en/formats/README.md)

[Maintenance and path migration](docs/en/contributing.md)

## License

[PolyForm Noncommercial 1.0.0](LICENSE) · [Commercial licensing](COMMERCIAL_LICENSE.md)

Bundled WavPack code uses the [BSD 3-Clause license](internal/codec/format/wavpack/license.txt).
