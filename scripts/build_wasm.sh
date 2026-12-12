#!/usr/bin/env bash
# Builds the deterministic cost engine for the browser with TinyGo and copies
# the matching runtime shim. Output lands in web/static/, which SvelteKit serves
# at the origin root.
#
# TinyGo's wasm_exec.js is not interchangeable with the standard Go shim: the
# module ABI differs, so both files are always refreshed together.
set -euo pipefail
cd "$(dirname "$0")/.."

out="web/static/dalangs_cost.wasm"
mkdir -p web/static

if ! command -v tinygo >/dev/null 2>&1; then
  echo "build_wasm: tinygo not found; install TinyGo 0.45.0 (https://tinygo.org/getting-started/install/)" >&2
  exit 1
fi

# -trimpath and -no-debug keep the committed artifact deterministic: the same
# source must produce the same bytes, or verify.sh leaves the tree dirty.
# -extldflags=--max-memory declares a ceiling on linear memory in the module
# itself: 64 MiB (1024 x 64 KiB pages). The largest shipped preset peaks near
# 16 MiB, so this is generous headroom rather than a tuning knob; the point is
# that a hostile or pathological input fails at the ceiling instead of growing
# until the tab or the worker dies. wasm32 cannot grow past a declared max.
(cd backend && CGO_ENABLED=0 tinygo build \
  -trimpath \
  -o "../$out" \
  -target=wasm \
  -opt=2 \
  -no-debug \
  -ldflags="-extldflags=--max-memory=67108864" \
  ./cmd/wasm)

exec_js="$(tinygo env TINYGOROOT)/targets/wasm_exec.js"
if [ ! -f "$exec_js" ]; then
  echo "build_wasm: TinyGo wasm_exec.js not found at $exec_js" >&2
  exit 1
fi
cp "$exec_js" web/static/wasm_exec.js

ls -lh "$out" web/static/wasm_exec.js
