.PHONY: gen test test-int bench bench-datasets codec-shared codec-wheel clean


BUILD_DIR=bin

ifeq ($(OS),Windows_NT)
CODEC_SHARED=$(BUILD_DIR)/eegdbcodec.dll
PS=powershell -NoProfile -ExecutionPolicy Bypass
else
UNAME_S := $(shell uname -s)
ifeq ($(UNAME_S),Darwin)
CODEC_SHARED=$(BUILD_DIR)/libeegdbcodec.dylib
else
CODEC_SHARED=$(BUILD_DIR)/libeegdbcodec.so
endif
PS=pwsh -NoProfile
endif

gen:
ifeq ($(OS),Windows_NT)
	$(PS) -File scripts/gen-all.ps1
else
	@chmod +x scripts/gen-all.sh
	./scripts/gen-all.sh
endif

test:
ifeq ($(OS),Windows_NT)
	$(PS) -Command "$$env:GOCACHE = if ($$env:GOCACHE) { $$env:GOCACHE } else { Join-Path ([System.IO.Path]::GetTempPath()) 'eegdb-codec-gocache' }; go test ./..."
else
	GOCACHE=$${GOCACHE:-/tmp/eegdb-codec-gocache} go test ./...
endif

test-int:
ifeq ($(OS),Windows_NT)
	$(PS) -Command "$$env:GOCACHE = if ($$env:GOCACHE) { $$env:GOCACHE } else { Join-Path ([System.IO.Path]::GetTempPath()) 'eegdb-codec-gocache' }; go test ./test/integration/... ./test/security/..."
else
	GOCACHE=$${GOCACHE:-/tmp/eegdb-codec-gocache} go test ./test/integration/... ./test/security/...
endif

bench:
ifeq ($(OS),Windows_NT)
	$(PS) -Command "$$env:GOCACHE = if ($$env:GOCACHE) { $$env:GOCACHE } else { Join-Path ([System.IO.Path]::GetTempPath()) 'eegdb-codec-gocache' }; go test ./test/bench/... -run '^$$' -bench . -benchmem"
else
	GOCACHE=$${GOCACHE:-/tmp/eegdb-codec-gocache} go test ./test/bench/... -run '^$$' -bench . -benchmem
endif

# Multi-dataset table. Copy test/bench/datasets.example.tsv → datasets.tsv and fill paths.
# Release-quality: BENCH_TIME=2s BENCH_COUNT=5 make bench-datasets
bench-datasets:
ifeq ($(OS),Windows_NT)
	@echo "bench-datasets is bash-oriented; run scripts/bench-datasets.sh under WSL/Git Bash"
else
	@chmod +x scripts/bench-datasets.sh
	./scripts/bench-datasets.sh $${BENCH_MANIFEST:-test/bench/datasets.example.tsv}
endif

codec-shared: gen
ifeq ($(OS),Windows_NT)
	$(PS) -Command "New-Item -ItemType Directory -Force -Path '$(BUILD_DIR)' | Out-Null; $$env:GOCACHE = if ($$env:GOCACHE) { $$env:GOCACHE } else { Join-Path ([System.IO.Path]::GetTempPath()) 'eegdb-codec-gocache' }; $$env:CGO_ENABLED='1'; go build -buildvcs=false -buildmode=c-shared -o '$(CODEC_SHARED)' ./cmd/eegdb-codec"
else
	@mkdir -p $(BUILD_DIR)
	GOCACHE=$${GOCACHE:-/tmp/eegdb-codec-gocache} CGO_ENABLED=1 go build -buildvcs=false -buildmode=c-shared -o $(CODEC_SHARED) ./cmd/eegdb-codec
endif

codec-wheel: codec-shared
ifeq ($(OS),Windows_NT)
	$(PS) -File scripts/build-codec-wheel.ps1
else
	@chmod +x scripts/build-codec-wheel.sh
	./scripts/build-codec-wheel.sh
endif

clean:
ifeq ($(OS),Windows_NT)
	$(PS) -Command "Remove-Item -Recurse -Force -ErrorAction SilentlyContinue '$(BUILD_DIR)','dist'; Remove-Item -Force -ErrorAction SilentlyContinue python/eegdb_codec/*.so,python/eegdb_codec/*.dylib,python/eegdb_codec/*.dll,python/eegdb_codec/*.h"
else
	rm -rf $(BUILD_DIR) dist python/eegdb_codec/*.so python/eegdb_codec/*.dylib python/eegdb_codec/*.dll python/eegdb_codec/*.h
endif
