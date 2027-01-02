#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
TOOLS_MODFILE="$ROOT_DIR/tools/go.mod"
RUN_STATIC_TOOLS="${RUN_STATIC_TOOLS:-true}"
RUN_VULN_CHECK="${RUN_VULN_CHECK:-true}"

cd "$ROOT_DIR"

check_formatting() {
  local unformatted
  unformatted="$(find . \
    -path './.git' -prune -o \
    -path './.build' -prune -o \
    -type f -name '*.go' -print \
    | sort \
    | xargs gofmt -l)"
  if [[ -n "$unformatted" ]]; then
    echo "ERROR: gofmt is required for:" >&2
    echo "$unformatted" >&2
    return 1
  fi
}

echo "[quality] Checking module manifests..."
go mod tidy -diff
go mod verify
go -C "$ROOT_DIR/tools" mod verify

echo "[quality] Checking formatting..."
check_formatting

echo "[quality] Checking documentation links..."
scripts/check-doc-links.sh

echo "[quality] Building all root-module packages and external-consumer fixture..."
go build ./...
consumer_bin="$(mktemp "${TMPDIR:-/tmp}/csspdf-consumer.XXXXXX")"
(
  trap 'rm -f "$consumer_bin" "${consumer_bin}.exe"' EXIT
  cd "$ROOT_DIR/testdata/external-consumer"
  go mod verify
  go build -o "${consumer_bin}.exe" .
)

echo "[quality] Running static analysis..."
go vet ./...
go run ./scripts/errorwrapcheck ./...

if [[ "$RUN_STATIC_TOOLS" == "true" ]]; then
  echo "[quality] Running pinned staticcheck and errcheck..."
  go tool -modfile="$TOOLS_MODFILE" staticcheck ./...
  go tool -modfile="$TOOLS_MODFILE" errcheck \
    -exclude scripts/errcheck-excludes.txt -ignoretests ./...
fi

echo "[quality] Running all tests..."
scripts/check-coverage.sh

if [[ "$RUN_VULN_CHECK" == "true" ]]; then
  echo "[quality] Scanning reachable dependencies with govulncheck..."
  go tool -modfile="$TOOLS_MODFILE" govulncheck ./...
fi

echo "[quality] OK"