#!/bin/sh
# Uses synthetic credentials and an isolated Compose project, never the local deployment.
set -eu
repo=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$repo"
command -v docker >/dev/null || { echo "Docker CLI is required" >&2; exit 1; }
command -v curl >/dev/null || { echo "curl is required" >&2; exit 1; }

sandbox=$(mktemp -d)
project="workbench-smoke-$(basename "$sandbox" | tr -cd 'A-Za-z0-9' | tr 'A-Z' 'a-z')-$$"
export WORKBENCH_CONFIG_FILE="$sandbox/config.json"
export WORKBENCH_ENV_FILE="$sandbox/.env"
export WORKBENCH_HOST_PORT="${WORKBENCH_SMOKE_PORT:-0}"
dc() {
  docker compose --project-name "$project" --project-directory "$repo" \
    --env-file "$WORKBENCH_ENV_FILE" --file "$repo/compose.yaml" --file "$repo/compose.web.yaml" "$@"
}
started=no
cleanup() {
  status=$?
  if [ "$started" = yes ]; then
    if [ "$status" -ne 0 ]; then dc logs --no-color >&2 || :; fi
    dc down --timeout 10 --volumes --remove-orphans || :
  fi
  rm -rf "$sandbox"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

cat >"$WORKBENCH_CONFIG_FILE" <<'JSON'
{
  "web": {"enabled": true},
  "listen": ":8080",
  "database": "/data/workbench.db",
  "public_url": "https://docker-smoke.example.invalid",
  "tenant": "smoke-tenant",
  "feishu": {"app_id": "cli_smoke", "enable_bot": false},
  "projects": [{"id":"smoke","name":"Smoke test","membership":"list","leads":["ou_smoke"],"no_external_model":true}]
}
JSON
cat >"$WORKBENCH_ENV_FILE" <<'ENV'
WORKBENCH_SESSION_KEY=synthetic-test-key-32-bytes-only-not-for-production
FEISHU_APP_SECRET=synthetic-only
ENV
chmod 0644 "$WORKBENCH_CONFIG_FILE"

dc config --quiet
echo "Compose config is valid"
[ "${1:-}" != "--config-only" ] || exit 0
docker info >/dev/null
started=yes
dc up --build --detach --wait --wait-timeout 90
addr=$(dc port workbench 8080)
case "$addr" in 127.0.0.1:*) ;; *) echo "Unexpected port binding: $addr" >&2; exit 1;; esac
base="http://$addr"
curl --noproxy '*' -fsSL --max-time 5 "$base/healthz" | grep -qx ok
curl --noproxy '*' -fsSL --max-time 5 "$base/app/" -o "$sandbox/index.html"
asset=$(grep -Eo '/app/assets/[^" ]+\.js' "$sandbox/index.html" | head -n1)
[ -n "$asset" ]
curl --noproxy '*' -fsS --max-time 5 "$base$asset" -o "$sandbox/frontend.js"
[ -s "$sandbox/frontend.js" ]
dc exec -T workbench sh -ec 'test -s /usr/share/doc/team-workbench-bot/LICENSE; test -s /data/workbench.db; printf persisted > /data/.smoke-marker'
dc up --force-recreate --no-build --detach --wait --wait-timeout 90
addr=$(dc port workbench 8080)
curl --noproxy '*' -fsSL --max-time 5 "http://$addr/healthz" | grep -qx ok
dc exec -T workbench sh -ec 'test -s /data/workbench.db; test "$(cat /data/.smoke-marker)" = persisted'
echo "Docker smoke passed: health, built TypeScript asset, and data volume survive container recreate"
