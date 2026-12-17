#!/usr/bin/env bash
# End-to-end guard for the browser app.
#
# Starts the real stack (frontend image + capped proxy) unless one is already
# running, then drives Chromium against it. Set DALANGS_E2E_BASE to point at a
# deployment you did not start; then nothing is started or stopped here.
#
#   ./scripts/e2e.sh
#   ./scripts/e2e.sh --grep consent
set -euo pipefail
cd "$(dirname "$0")/.." || exit 1
# Absolute compose path: cleanup runs from web/ after the cd below, so a
# relative -f would silently fail and leave the stack running.
ROOT_DIR="$(pwd)"

compose=(docker compose -f "$ROOT_DIR/deploy/docker-compose.yml" --profile full)
base="${DALANGS_E2E_BASE:-}"
started=0

cleanup() {
	if [ "$started" = "1" ]; then
		"${compose[@]}" down >/dev/null 2>&1 || true
	fi
}
trap cleanup EXIT

if [ -z "$base" ]; then
	command -v docker >/dev/null || {
		echo "e2e: docker is needed to start the stack, or set DALANGS_E2E_BASE" >&2
		exit 1
	}
	# Do not tear down a stack the developer already had running.
	if "${compose[@]}" ps --status running --services 2>/dev/null | grep -qx 'web'; then
		echo "e2e: reusing the running stack"
	else
		echo "e2e: starting the stack"
		"${compose[@]}" up --build -d --wait
		started=1
	fi
	base="http://localhost:${WEB_PORT:-3030}"
fi

echo "e2e: $base"
cd web
# No `exec`: replacing the shell would skip the EXIT trap and leak the stack.
DALANGS_E2E_BASE="$base" npx playwright test "$@"
