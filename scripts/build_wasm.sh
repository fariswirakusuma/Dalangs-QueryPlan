#!/usr/bin/env bash
# Builds the deterministic cost engine for the browser and refreshes the Go
# wasm_exec.js shim that must match the Go version used here.
# Output lands in web/static/, which SvelteKit serves at the origin root.
set -euo pipefail
cd "$(dirname "$0")/.."

out="web/static/dalangs_cost.wasm"
mkdir -p web/static

# -buildvcs=false matters for a committed artifact: without it the binary embeds
# vcs.revision/vcs.modified, so every commit rewrites these bytes and verify.sh
# leaves the tree dirty. Same source must mean same bytes.
(cd backend && CGO_ENABLED=0 GOOS=js GOARCH=wasm go build -trimpath -buildvcs=false -ldflags="-s -w" -o "../$out" ./cmd/wasm)

exec_js=""
for candidate in "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$(go env GOROOT)/misc/wasm/wasm_exec.js"; do
  if [ -f "$candidate" ]; then exec_js="$candidate"; break; fi
done
if [ -z "$exec_js" ]; then
  echo "build_wasm: wasm_exec.js not found in GOROOT" >&2
  exit 1
fi
cp "$exec_js" web/static/wasm_exec.js

ls -lh "$out" web/static/wasm_exec.js
