# EEGDB Codec Architecture

## Layout

```
pkg/wire/          Wire constants and Event types (single source of truth)
pkg/codec/         Public encode/decode API
internal/codec/    Algorithm implementations (not importable externally)
cmd/eegdb-codec/   C ABI read codec shared library
python/eegdb_codec Python ctypes wrapper
gen/constants/     Generates Python + C constants from pkg/wire
test/bench/        EEG codec benchmarks
test/integration/  Integration tests
test/security/     Security tests
```

## Dependency flow

1. `pkg/wire` has zero dependencies.
2. `internal/codec/*` implements signal, block, format, multichannel, and lossy codecs.
3. `pkg/codec` exposes stable entry points and routes through a registry.
4. `cmd/eegdb-codec` is a thin C bridge over `pkg/codec`.

## Code generation

Run `make gen` to regenerate:

- `python/eegdb_codec/_constants.py`
- `api/generated_wire.h`
- `api/eegdb_codec.h`

Do not edit generated files by hand.

### C ABI (`api/` + `cmd/eegdb-codec/`)

- `pkg/codec/cabi.go` implements decode logic (`DecodeRaw`, `CABISupported`)
- `cmd/eegdb-codec/export.go` is a thin `//export` bridge only
- Python `eegdb_codec` imports wire/CABI constants from generated `_constants.py`

## Migration status

| Phase | Status |
|-------|--------|
| 0 Scaffolding | Done |
| 1 wire + block + segment | Done |
| 2 signal layer | Done |
| 3 format + wavpack | Done |
| 4 registry + facade | Done |
| 5 C ABI + Python | Done |
| 6 benchmark + docs | Done |

`pkg/codec` is the public encode/decode API. Implementations live under `internal/codec/*`.

### Registry (`internal/codec/registry/`)

Decode routing is registry-driven: each `wire.Algo` registers a decoder at init time instead of growing `switch` statements.

### Strategy (`internal/codec/strategy/`)

Encode candidate selection (e.g. BlockCodecBest) lives in the strategy layer.

### Signal layer (`internal/codec/signal/`)

| Package | Algorithms |
|---------|------------|
| `deltabp` | Delta+BitPack int16/int32, segmented EDBS |
| `rice` | Predictive Rice int16/int32 |
| `framebp` | Frame BitPack int32 |
| `gorilla` | Gorilla XOR float32/float64 |
| `simple8b` | Simple8b int64 |
| `events` | Event dict encoding |

### Format layer (`internal/codec/format/`)

| Package | Algorithms |
|---------|------------|
| `flac` | Mono FLAC PCM + MCFB multi-channel bundles |
| `wavpack` | Mono WavPack PCM (`wvencode` encoder + `native` CGO decoder) |

WavPack `native/vendor/` duplicate C sources were removed; only root-level C files are compiled via CGO.
