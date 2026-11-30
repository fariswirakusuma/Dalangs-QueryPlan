#!/usr/bin/env bash
# One command for the whole local stack.
#
#   ./scripts/dev.sh
#
# Proxy in its Lambda-capped container (256 MB, 0.25 vCPU, read-only), SvelteKit
# on the host so HMR is instant. The browser is on the host, so the app talks to
# the proxy through localhost and the proxy's origin allowlist covers it.
#
# Want everything containerised instead?
#   docker compose -f deploy/docker-compose.yml --profile full up --build --wait
set -euo pipefail
cd "$(dirname "$0")/.." || exit 1

# Fixed, non-standard pair so a stale server from another project cannot
# collide: 3030 frontend, 9090 proxy. Override with WEB_PORT / PORT.
PORT="${PORT:-9090}"
WEB_PORT="${WEB_PORT:-3030}"
export PORT WEB_PORT
# Vite reads these: the dev server port, and where /api should be proxied.
export DALANGS_PROXY_URL="http://localhost:${PORT}"
export DALANGS_WEB_PORT="$WEB_PORT"

if command -v docker >/dev/null; then
	printf 'dev: proxy on :%s (Lambda caps)\n' "$PORT"
	docker compose -f deploy/docker-compose.yml up -d --build --wait
	# Only tear down what this script started; leaving a stack you already had
	# running is friendlier than silently removing it.
	trap 'docker compose -f deploy/docker-compose.yml stop proxy >/dev/null 2>&1 || true' EXIT
else
	printf 'dev: docker not available, start the proxy yourself on :%s\n' "$PORT" >&2
fi

if [ ! -d web/node_modules ]; then
	(cd web && npm install --no-audit --no-fund)
fi

printf 'dev: frontend on http://localhost:%s\n' "$WEB_PORT"
cd web && exec npm run dev
