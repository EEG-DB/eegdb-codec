#!/usr/bin/env bash
# Build the EEGDB Python read codec wheel with the platform native library bundled.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PY_ROOT="${ROOT}/python"
PKG_DIR="${PY_ROOT}/eegdb_codec"
WHEELHOUSE="${ROOT}/dist/python"

mkdir -p "${PKG_DIR}" "${WHEELHOUSE}"

case "$(uname -s)" in
  Darwin)
    LIB_NAME="libeegdbcodec.dylib"
    ;;
  Linux)
    LIB_NAME="libeegdbcodec.so"
    ;;
  MINGW*|MSYS*|CYGWIN*)
    LIB_NAME="eegdbcodec.dll"
    ;;
  *)
    echo "unsupported platform: $(uname -s)" >&2
    exit 1
    ;;
esac

echo "Building native codec: ${PKG_DIR}/${LIB_NAME}"
export GOCACHE="${GOCACHE:-${TMPDIR:-/tmp}/eegdb-gocache}"
rm -f \
  "${PKG_DIR}/libeegdbcodec.so" \
  "${PKG_DIR}/libeegdbcodec.dylib" \
  "${PKG_DIR}/libeegdbcodec.dll" \
  "${PKG_DIR}/eegdbcodec.dll" \
  "${PKG_DIR}/libeegdbcodec.h" \
  "${PKG_DIR}/eegdbcodec.h"
CGO_ENABLED=1 go build -buildvcs=false -buildmode=c-shared -o "${PKG_DIR}/${LIB_NAME}" ./cmd/eegdb-codec
rm -f "${PKG_DIR}/libeegdbcodec.h" "${PKG_DIR}/eegdbcodec.h"

echo "Building wheel into ${WHEELHOUSE}"
cd "${PY_ROOT}"
if python3 -m build --version >/dev/null 2>&1; then
  python3 -m build --wheel --outdir "${WHEELHOUSE}"
elif python3 -c "import wheel" >/dev/null 2>&1; then
  python3 -m pip wheel --no-deps --no-build-isolation --wheel-dir "${WHEELHOUSE}" .
else
  python3 "${ROOT}/scripts/build-codec-wheel.py" "${PY_ROOT}" "${WHEELHOUSE}"
fi

echo "Wheel output:"
ls -1 "${WHEELHOUSE}"/eegdb_codec-*.whl
