#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
BASE_REF="${BASE_REF:-HEAD~1}"
BENCH_COUNT="${BENCH_COUNT:-6}"
BENCH_TIME="${BENCH_TIME:-5x}"
MAX_ALLOC_REGRESSION_PCT="${MAX_ALLOC_REGRESSION_PCT:-5.0}"

cd "$ROOT_DIR"

if ! git cat-file -e "${BASE_REF}^{commit}" >/dev/null 2>&1; then
  echo "[bench-allocs] Base commit '${BASE_REF}' unavailable; running head-only allocation smoke..."
  go test . -run '^$' -bench '^BenchmarkRenderWorkloads$' -benchtime="$BENCH_TIME" -count=1 -benchmem
  exit 0
fi

head_sha="$(git rev-parse HEAD)"
base_sha="$(git merge-base "$BASE_REF" HEAD 2>/dev/null || git rev-parse "${BASE_REF}^{commit}")"
if [[ "$base_sha" == "$head_sha" ]]; then
  base_sha="$(git rev-parse "${BASE_REF}^{commit}")"
fi

tmp_dir="$(mktemp -d "${TMPDIR:-/tmp}/csspdf-bench-allocs.XXXXXX")"
worktree_dir="$tmp_dir/base"
base_out="$tmp_dir/base.bench"
head_out="$tmp_dir/head.bench"

cleanup() {
  git worktree remove --force "$worktree_dir" >/dev/null 2>&1 || true
  rm -rf "$tmp_dir"
}
trap cleanup EXIT

git worktree add --detach "$worktree_dir" "$base_sha" >/dev/null

echo "[bench-allocs] Measuring base (${base_sha:0:7})..."
(
  cd "$worktree_dir"
  go test . -run '^$' -bench '^BenchmarkRenderWorkloads$' -benchtime="$BENCH_TIME" -count="$BENCH_COUNT" -benchmem
) > "$base_out"

echo "[bench-allocs] Measuring current worktree against base (${base_sha:0:7})..."
go test . -run '^$' -bench '^BenchmarkRenderWorkloads$' -benchtime="$BENCH_TIME" -count="$BENCH_COUNT" -benchmem > "$head_out"

echo "[bench-allocs] benchstat summary:"
go tool -modfile="$ROOT_DIR/tools/go.mod" benchstat "$base_out" "$head_out"

echo "[bench-allocs] Enforcing max allocation regression <= ${MAX_ALLOC_REGRESSION_PCT}%..."
awk -v max_pct="$MAX_ALLOC_REGRESSION_PCT" '
function record(kind, line,    i, name, b_op, allocs_op) {
  if (line !~ /^BenchmarkRenderWorkloads\//) return
  split(line, f, /[[:space:]]+/)
  name = f[1]
  sub(/-[0-9]+$/, "", name)
  for (i = 2; i <= length(f); i++) {
    if (f[i] == "B/op") b_op = f[i - 1] + 0
    if (f[i] == "allocs/op") allocs_op = f[i - 1] + 0
  }
  if (kind == "base") {
    base_b[name] += b_op
    base_a[name] += allocs_op
    base_n[name]++
  } else {
    head_b[name] += b_op
    head_a[name] += allocs_op
    head_n[name]++
  }
}
FNR == NR { record("base", $0); next }
{ record("head", $0) }
END {
  failed = 0
  for (name in head_n) {
    if (!(name in base_n) || base_n[name] == 0) continue
    bb = base_b[name] / base_n[name]
    hb = head_b[name] / head_n[name]
    ba = base_a[name] / base_n[name]
    ha = head_a[name] / head_n[name]
    pct_b = (bb > 0) ? ((hb - bb) * 100.0 / bb) : 0
    pct_a = (ba > 0) ? ((ha - ba) * 100.0 / ba) : 0
    printf "[bench-allocs] %-52s B/op: %+.2f%% (%.0f -> %.0f)  allocs/op: %+.2f%% (%.0f -> %.0f)\n", name, pct_b, bb, hb, pct_a, ba, ha
    if (pct_b > max_pct || pct_a > max_pct) {
      printf "ERROR: %s exceeded +%s%% allocation budget (B/op %+.2f%%, allocs/op %+.2f%%)\n", name, max_pct, pct_b, pct_a > "/dev/stderr"
      failed = 1
    }
  }
  exit failed
}
' "$base_out" "$head_out"

echo "[bench-allocs] OK"
