# eegdb-codec

Native compression and read-decompression codecs for EEGDB.

This repository contains:

- Go codec implementations under `pkg/compress`
- stable EEGDB wire constants and event types under `pkg/common`
- a C ABI read codec in `cmd/eegdb-codec`
- a Python wrapper and wheel build under `python/eegdb_codec`

Python clients only use the native read codec. Database writes still happen by
uploading EDF/CDT data to EEGDB over TCP.

## Build

```bash
make test
make codec-shared
make codec-wheel
```
