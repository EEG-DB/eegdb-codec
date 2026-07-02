.PHONY: test codec-shared codec-wheel clean

BUILD_DIR=bin

ifeq ($(OS),Windows_NT)
CODEC_SHARED=$(BUILD_DIR)/eegdbcodec.dll
else
UNAME_S := $(shell uname -s)
ifeq ($(UNAME_S),Darwin)
CODEC_SHARED=$(BUILD_DIR)/libeegdbcodec.dylib
else
CODEC_SHARED=$(BUILD_DIR)/libeegdbcodec.so
endif
endif

test:
	GOCACHE=$${GOCACHE:-/tmp/eegdb-codec-gocache} go test ./...

codec-shared:
	@mkdir -p $(BUILD_DIR)
	GOCACHE=$${GOCACHE:-/tmp/eegdb-codec-gocache} CGO_ENABLED=1 go build -buildvcs=false -buildmode=c-shared -o $(CODEC_SHARED) ./cmd/eegdb-codec

codec-wheel:
	@chmod +x scripts/build-codec-wheel.sh
	./scripts/build-codec-wheel.sh

clean:
	rm -rf $(BUILD_DIR) dist python/eegdb_codec/*.so python/eegdb_codec/*.dylib python/eegdb_codec/*.dll python/eegdb_codec/*.h
