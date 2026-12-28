# Payloads and algorithm IDs

[Documentation](../../../README.en.md#documentation) · [简体中文](../../zh-CN/formats/README.md)

Use the persisted algorithm ID to dispatch each block. Policy names do not identify a wire format.

## [Algorithm table](../../../pkg/wire/algo.go)

| ID | Symbol | Purpose |
| --- | --- | --- |
| 0x00 | `AlgoNone` | uncompressed passthrough |
| 0x01 | `AlgoDeltaBitPack` | delta + bitpack for PCM-like integer signals |
| 0x02 | `AlgoDeltaOfDeltaS8b` | delta-of-delta + Simple8b for int64 sequences |
| 0x03 | `AlgoGorillaXOR` | Gorilla-style XOR compression for floats |
| 0x04 | `AlgoRLE` | dictionary/RLE event encoding |
| 0x05 | `AlgoFrameBitPack` | frame bitpack for int32 |
| 0x10 | `AlgoLZ4` | block wrapper: LZ4 around an inner signal payload |
| 0x11 | `AlgoZstd` | block wrapper: Zstd around an inner signal payload |
| 0x12 | `AlgoFLAC` | single-channel FLAC PCM |
| 0x13 | `AlgoWavPack` | single-channel WavPack PCM |
| 0x14 | `AlgoMultiChannelFLAC` | multi-channel FLAC bundle (MCFB) |
| 0x15 | `AlgoDWTLossy` | DWT lossy transform codec |
| 0x16 | `AlgoDCTLossy` | DCT lossy transform codec |
| 0x17 | `AlgoPredictiveRice` | predictive residual + Rice coding |
| 0x18 | `AlgoMultiChannelRice` | multi-channel Rice bundle |
| 0x19 | `AlgoGraphRice` | graph-structured channel Rice coding |
| 0x1A | `AlgoUVQuantize` | float quantization to uV-step int16/int24 PCM |
| 0x1B | `AlgoAdaptivePCM` | frame-adaptive delta/Rice/patched-bitpack PCM |
| 0x1C | `AlgoLPCRice` | partitioned linear prediction + Rice residuals |
| 0x1D | `AlgoSharedHuffman` | self-contained framed PCM with a shared Huffman model |
| 0x1E | `AlgoSharedHuffmanRef` | framed PCM referencing a container-managed Huffman model |
| 0x1F | `AlgoColumnar` | discrete or independently shuffled integer frames |
| 0x20 | `AlgoRANS` | predictive PCM with a per-chunk rANS distribution |

## Decode a signal block

Read the persisted type, original count, algorithm and payload. Type codes 1 through 5 represent INT16, INT24, FLOAT32, FLOAT64 and INT64. INT24 occupies int32 in memory. Events use 0xFF. The algorithm identifies the actual representation selected by the encoder.

Signal coding uses differences, residuals, floating-point XOR or an event dictionary. Segmented Delta uses EDBS with independent starts and bit widths. Half-open ranges must fit the original count. Equal endpoints yield an empty result.

For LZ4 or Zstd, read the inner algorithm byte, a little-endian uint32 uncompressed length and the compressed body at offset 5. Validate the declared size against 256 MiB and type-specific count limits. A range request may require full outer decompression. For an inner Delta payload, inspect EDBS and the channel width before reconstructing the requested samples. FLAC, WavPack, bundles and shared-model payloads have dedicated layouts. SHR1 requires its enclosing dictionary.

## C decoding contract

The numeric C decoder exposes ABI 2 and payload version 1. Status 0 means success, 1 invalid argument, 2 decode failure, 3 insufficient capacity and 4 unsupported pair. On status 3, `outputLen` reports required bytes.

- [Shared Huffman payloads](shared-huffman.md)
