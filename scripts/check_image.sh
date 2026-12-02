#!/usr/bin/env bash
# Asserts a built proxy image carries the proxy and nothing from the browser
# side of the artifact boundary: no .wasm module, no wasm_exec.js, no cost engine
# source, no node_modules. Run after `docker build`; CI runs it for both images.
#
#   ./scripts/check_image.sh dalangs-proxy:dev
#   ./scripts/check_image.sh dalangs-proxy:lambda lambda
set -uo pipefail

image="${1:?usage: check_image.sh <image> [lambda]}"
flavour="${2:-dev}"

fail=0
fail_one() { printf 'FAIL: %s\n' "$1"; fail=1; }

command -v docker >/dev/null || { echo "check_image: docker not installed" >&2; exit 1; }

cid="$(docker create "$image")" || { echo "check_image: cannot create $image" >&2; exit 1; }
# The listing is written to a file, not piped into grep -q: with pipefail an
# early grep exit turns into SIGPIPE (141) and a present file reads as missing.
listing="$(mktemp)"
trap 'rm -f "$listing"; docker rm -f "$cid" >/dev/null 2>&1' EXIT
docker export "$cid" | tar -tf - > "$listing"

if [ "$flavour" = "lambda" ]; then
  # The Go runtime starts /var/task/bootstrap: no /server and no adapter extension.
  grep -qxF 'var/task/bootstrap' "$listing" ||
    fail_one "lambda image is missing /var/task/bootstrap"
  if grep -qE 'lambda-adapter' "$listing"; then
    fail_one "lambda image still carries the Web Adapter extension"
  fi
else
  grep -qxF 'server' "$listing" || fail_one "image is missing /server"
fi

# The wasm engine ships to the browser from web/static. If any of it appears
# here, the boundary broke and the container is carrying code it must not have.
for forbidden in '\.wasm$' 'wasm_exec\.js' '(^|/)go\.mod$' '(^|/)node_modules/' '(^|/)internal/'; do
  if grep -Eq "$forbidden" "$listing"; then
    fail_one "image contains /$forbidden — the wasm engine belongs in the browser, not the container"
  fi
done

if [ "$fail" -ne 0 ]; then
  exit 1
fi
printf 'image: ok (%s, %s entries)\n' "$image" "$(wc -l < "$listing" | tr -d ' ')"
