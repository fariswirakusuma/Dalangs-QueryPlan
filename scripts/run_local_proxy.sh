#!/usr/bin/env bash
# Runs the stateless proxy the way AWS Lambda caps it: 256 MB, 0.25 vCPU,
# read-only root filesystem. Catches OOM and write-to-disk bugs locally.
set -euo pipefail
cd "$(dirname "$0")/.."

image="dalangs-proxy:dev"
port="${PORT:-8080}"

command -v docker >/dev/null || { echo "run_local_proxy: docker not installed" >&2; exit 1; }

docker build -f deploy/Dockerfile.backend -t "$image" .

exec docker run --rm --name dalangs-proxy \
  -p "${port}:8080" \
  --memory="256m" --memory-swap="256m" --cpus="0.25" \
  --read-only --tmpfs /tmp \
  -e PORT=8080 \
  -e ALLOWED_ORIGINS="${ALLOWED_ORIGINS:-http://localhost:5173,http://localhost:5174}" \
  -e UPSTREAM_URL="${UPSTREAM_URL:-https://api.openai.com/v1/chat/completions}" \
  -e UPSTREAM_KEY="${UPSTREAM_KEY:-}" \
  "$image"
