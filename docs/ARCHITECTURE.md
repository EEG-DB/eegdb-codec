# EEGDB Codec Architecture

## Layout

```
pkg/wire/          Wire constants and Event types (single source of truth)
pkg/codec/         Public encode/decode API
internal/codec/    Algorithm implementations (not importable externally)
cmd/eegdb-codec/   C ABI read codec shared library
python/eegdb_codec Python ctypes wrapper
gen/constants/     Generates Python + C constants from pkg/wire
test/              Integration, benchmark, and security tests (later phases)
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

Do not edit generated files by hand.

## Migration status

| Phase | Status |
|-------|--------|
| 0 Scaffolding | Done |
| 1 wire + block + segment | Done |
| 2 signal layer | Pending |
| 3 format + wavpack | Pending |
| 4 registry + facade | Pending |
| 5 C ABI + Python | Pending |
| 6 benchmark + docs | Pending |

Legacy code under `pkg/common` and `pkg/compress` remains until Phase 4 completes.
