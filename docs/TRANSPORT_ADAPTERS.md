# Transport adapters

`eegdb-codec` owns compression and decompression algorithms. It does not own
EEGDB's HTTP or TCP schemas, framing, authentication, request IDs, or protocol
code generation.

The public `BlockCodec` IDs are stable and transport-neutral:

| Codec | Public codec ID |
|---|---:|
| LZ4 | 0 |
| Zstd | 1 |
| FLAC | 2 |
| WavPack | 3 |
| Fast | 4 |
| Balanced | 5 |
| Smallest | 6 |

EEGDB Protobuf v1 reserves enum value `0` for `UNSPECIFIED`, so its transport
adapter maps explicit values using:

```text
protobuf BlockCodec = codec BlockCodec + 1
codec BlockCodec    = protobuf BlockCodec - 1
```

`UNSPECIFIED` is resolved by the EEGDB server to `BlockCodecBalanced`. This mapping
belongs in EEGDB and its clients; importing the database protocol into this
codec library would reverse the dependency direction.
