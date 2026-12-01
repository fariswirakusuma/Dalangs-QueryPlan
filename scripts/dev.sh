#!/usr/bin/env bash
# One command for the whole local stack.
#
#   ./scripts/dev.sh
#
# Proxy in its Lambda-capped container (256 MB, 0.25 vCPU, read-only), SvelteKit
# on the host so HMR is instant. Frontend on :3030, proxy on :9090.
#
# If the frontend is already listening on :3030 (a previous dev.sh, or the
# compose web service), do not start a second Vite: strictPort would fail and two
# dev servers would fight over the same port.
set -euo pipefail
cd "$(dirname "$0")/.." || exit 1

PORT="${PORT:-9090}"
WEB_PORT="${WEB_PORT:-3030}"
export PORT WEB_PORT
# Vite reads these: the dev server port, and where /api should be proxied.
export DALANGS_PROXY_URL="http://localhost:${PORT}"
export DALANGS_WEB_PORT="$WEB_PORT"

if command -v docker >/dev/null; then
	printf 'dev: proxy on :%s (Lambda caps)\n' "$PORT"
	docker compose -f deploy/docker-compose.yml up -d --build --wait
	trap 'docker compose -f deploy/docker-compose.yml stop proxy >/dev/null 2>&1 || true' EXIT
else
	printf 'dev: docker not available, start the proxy yourself on :%s\n' "$PORT" >&2
fi

if [ ! -d web/node_modules ]; then
	(cd web && npm install --no-audit --no-fund)
fi

frontend_up() {
	command -v curl >/dev/null && curl -fsS "http://127.0.0.1:${WEB_PORT}/" >/dev/null 2>&1
}

if frontend_up; then
	printf 'dev: frontend already listening on http://localhost:%s — leaving it alone\n' "$WEB_PORT"
else
	printf 'dev: frontend on http://localhost:%s (HMR)\n' "$WEB_PORT"
	(cd web && npm run dev) &
	frontend_pid=$!
	trap 'kill "$frontend_pid" >/dev/null 2>&1; docker compose -f deploy/docker-compose.yml stop proxy >/dev/null 2>&1 || true' EXIT
fi

printf 'dev: proxy on :%s. Press Ctrl-C to stop.\n' "$PORT"
while true; do sleep 3600; done
