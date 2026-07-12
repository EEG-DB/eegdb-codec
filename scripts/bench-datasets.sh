#!/usr/bin/env bash
# Run BenchmarkEEGCodecs across a TSV dataset list and emit a summary table.
#
# Usage:
#   ./scripts/bench-datasets.sh
#   ./scripts/bench-datasets.sh test/bench/datasets.tsv
#   BENCH_FILTER='BenchmarkEEGCodecs/.*/encode$' ./scripts/bench-datasets.sh
#
# Env overrides:
#   BENCH_FILTER   go -bench regexp (default: BenchmarkEEGCodecs)
#   BENCH_TIME     go -benchtime (default: 1x for smoke; use 2s for release)
#   BENCH_COUNT    go -count (default: 1)
#   GOCACHE        default /tmp/eegdb-codec-gocache
#   OUT_DIR        default /tmp/eegdb-codec-bench-runs/<timestamp>

set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
MANIFEST="${1:-$ROOT/test/bench/datasets.example.tsv}"
BENCH_FILTER="${BENCH_FILTER:-BenchmarkEEGCodecs}"
BENCH_TIME="${BENCH_TIME:-1x}"
BENCH_COUNT="${BENCH_COUNT:-1}"
GOCACHE="${GOCACHE:-/tmp/eegdb-codec-gocache}"
STAMP="$(date +%Y%m%d-%H%M%S)"
OUT_DIR="${OUT_DIR:-/tmp/eegdb-codec-bench-runs/$STAMP}"

if [[ ! -f "$MANIFEST" ]]; then
  echo "manifest not found: $MANIFEST" >&2
  echo "Copy test/bench/datasets.example.tsv → test/bench/datasets.tsv and fill paths." >&2
  exit 1
fi

mkdir -p "$OUT_DIR"
SUMMARY="$OUT_DIR/summary.tsv"
echo -e "dataset\tcodec\top\tratio\tbits_per_sample\tns_op\tmb_s\traw_log" >"$SUMMARY"

echo "manifest: $MANIFEST"
echo "out_dir:  $OUT_DIR"
echo "filter:   $BENCH_FILTER  benchtime=$BENCH_TIME  count=$BENCH_COUNT"
echo

# Parse one Go bench line into summary fields.
# Example:
# BenchmarkEEGCodecs/graph-rice/encode-12  20  71945102 ns/op  2.16 MB/s  4.035 bits/sample  3.965 ratio ...
parse_line() {
  local dataset="$1"
  local line="$2"
  local log="$3"
  local name codec op rest
  name="${line%% *}"
  # Strip GOMAXPROCS suffix: .../encode-12 → .../encode
  name="${name%-*}"
  # BenchmarkEEGCodecs/<codec>/<op>
  rest="${name#BenchmarkEEGCodecs/}"
  codec="${rest%%/*}"
  op="${rest#*/}"
  [[ "$codec" == "$rest" ]] && return 0

  local ratio bits ns mb
  ratio="$(echo "$line" | grep -oE '[0-9.]+ ratio' | awk '{print $1}' | tail -1 || true)"
  bits="$(echo "$line" | grep -oE '[0-9.]+ bits/sample' | awk '{print $1}' | tail -1 || true)"
  ns="$(echo "$line" | grep -oE '[0-9.]+ ns/op' | awk '{print $1}' | head -1 || true)"
  mb="$(echo "$line" | grep -oE '[0-9.]+ MB/s' | awk '{print $1}' | head -1 || true)"
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
    "$dataset" "$codec" "$op" "${ratio:-}" "${bits:-}" "${ns:-}" "${mb:-}" "$(basename "$log")"
}

run_one() {
  local name="$1" path="$2" channels="$3" rate="$4" notes="$5"
  local log="$OUT_DIR/${name}.log"
  local -a env_args=( "GOCACHE=$GOCACHE" )

  echo "=== dataset=$name channels=$channels rate=$rate path=${path:--} ($notes) ==="

  unset EEGDB_BENCH_INT16 EEGDB_BENCH_CHANNELS EEGDB_BENCH_RATE || true
  if [[ -n "$path" && "$path" != "-" ]]; then
    if [[ ! -f "$path" ]]; then
      echo "SKIP $name: file not found: $path" | tee "$log"
      return 0
    fi
    export EEGDB_BENCH_INT16="$path"
    export EEGDB_BENCH_CHANNELS="$channels"
    export EEGDB_BENCH_RATE="$rate"
  else
    unset EEGDB_BENCH_INT16 EEGDB_BENCH_CHANNELS EEGDB_BENCH_RATE
  fi

  (
    cd "$ROOT"
    export GOCACHE
    go test ./test/bench/... \
      -run '^$' \
      -bench "$BENCH_FILTER" \
      -benchmem \
      -benchtime="$BENCH_TIME" \
      -count="$BENCH_COUNT"
  ) 2>&1 | tee "$log"

  while IFS= read -r line; do
    case "$line" in
      BenchmarkEEGCodecs/*) parse_line "$name" "$line" "$log" >>"$SUMMARY" ;;
    esac
  done <"$log"
  echo
}

while IFS=$'\t' read -r name path channels rate notes || [[ -n "${name:-}" ]]; do
  # strip CR
  name="${name%$'\r'}"
  path="${path%$'\r'}"
  channels="${channels%$'\r'}"
  rate="${rate%$'\r'}"
  notes="${notes%$'\r'}"

  [[ -z "${name:-}" ]] && continue
  [[ "$name" == \#* ]] && continue
  [[ "$name" == "name" ]] && continue

  run_one "$name" "${path:-}" "${channels:-0}" "${rate:-256}" "${notes:-}"
done <"$MANIFEST"

# Human-readable markdown pivot: encode ratio by dataset×codec
MD="$OUT_DIR/summary.md"
{
  echo "# EEG codec multi-dataset summary"
  echo
  echo "- manifest: \`$MANIFEST\`"
  echo "- generated: $(date -Iseconds)"
  echo "- filter: \`$BENCH_FILTER\`  benchtime=\`$BENCH_TIME\` count=\`$BENCH_COUNT\`"
  echo
  echo "## Encode compression (ratio ↑ better, bits/sample ↓ better)"
  echo
  echo "| dataset | codec | ratio | bits/sample | ns/op | MB/s |"
  echo "|---------|-------|------:|------------:|------:|-----:|"
  awk -F'\t' 'NR>1 && $3=="encode" {
    printf "| %s | %s | %s | %s | %s | %s |\n", $1, $2, $4, $5, $6, $7
  }' "$SUMMARY"
  echo
  echo "Full TSV: \`$SUMMARY\`"
  echo "Per-dataset logs: \`$OUT_DIR/*.log\`"
} >"$MD"

echo "Wrote $SUMMARY"
echo "Wrote $MD"
echo
column -t -s $'\t' "$SUMMARY" 2>/dev/null || cat "$SUMMARY"
