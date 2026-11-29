#!/usr/bin/env bash
# Boots the stateless proxy through deploy/docker-compose.yml, which applies the
# same caps AWS Lambda gives us: 256 MB, 0.25 vCPU, read-only root filesystem.
set -euo pipefail
cd "$(dirname "$0")/.."

command -v docker >/dev/null || { echo "run_local_proxy: docker not installed" >&2; exit 1; }

exec docker compose -f deploy/docker-compose.yml up --build "$@"
