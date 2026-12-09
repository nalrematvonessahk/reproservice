#!/usr/bin/env bash
# One-command start of the ReproService demo stand (DEMO-80).
#
# Builds and starts the stand, waits until the controller is healthy, then shows the
# whole loop on the demo system: a lost payment response leads to a double charge
# (ORIGINAL_FAILURE), and the reducer shrinks the faults to the minimal set.
#
# Needs: Docker with the Compose plugin, curl, bash (Git Bash on Windows).
# Usage, from the repository root:
#   scripts/quickstart.sh
#   REPRO_CONTROLLER_PORT=7100 scripts/quickstart.sh   # if port 7000 is taken
#
# Nothing is published beyond 127.0.0.1. Stop the stand with
#   docker compose -f deploy/docker-compose.yml down
set -euo pipefail

port="${REPRO_CONTROLLER_PORT:-7000}"
api="http://127.0.0.1:${port}"
compose=(docker compose -f deploy/docker-compose.yml)
if [ "$port" != 7000 ]; then
  compose+=(-f deploy/compose.local-port.yml)
  export REPRO_CONTROLLER_PORT="$port"
fi

say() { printf '\n==> %s\n' "$*"; }
die() { printf '\nquickstart: %s\n' "$*" >&2; exit 1; }
field() { # field <json> <name>: first string or bare value of "name" (no jq needed)
  printf '%s' "$1" | tr -d '\n' | sed -n "s/.*\"$2\":\"\{0,1\}\([^\",}]*\).*/\1/p" | head -n 1
}

[ -f deploy/docker-compose.yml ] || die "run this from the repository root"
command -v docker >/dev/null || die "docker is not installed (https://docs.docker.com/get-docker/)"
docker compose version >/dev/null 2>&1 || die "the Docker Compose plugin is missing (docker compose version failed)"
docker info >/dev/null 2>&1 || die "the Docker daemon is not running"
command -v curl >/dev/null || die "curl is not installed"

say "Building and starting the stand (first build takes a few minutes)"
"${compose[@]}" up -d --build

say "Waiting for the controller on ${api}"
for i in $(seq 1 90); do
  if curl -sf "${api}/healthz" >/dev/null 2>&1; then break; fi
  [ "$i" = 90 ] && die "controller not healthy after 180 s; see: ${compose[*]} logs controller"
  sleep 2
done
echo "controller is up"

say "Importing the demo scenario (config/scenario.example.json)"
resp=$(curl -s -X POST "${api}/api/scenarios" -H 'Content-Type: application/json' -d @config/scenario.example.json)
version=$(field "$resp" version_id)
[ -n "$version" ] || die "import failed: $resp"
echo "version ${version}"

say "Running it: the proxy drops a successful payment response, orders retries"
resp=$(curl -s -X POST "${api}/api/runs" -H 'Content-Type: application/json' \
  -d "{\"version_id\":\"${version}\",\"idempotency_key\":\"quickstart-$(date +%s)\"}")
run=$(field "$resp" run_id)
[ -n "$run" ] || die "run not started: $resp"
state=""
for i in $(seq 1 60); do
  resp=$(curl -s "${api}/api/runs/${run}")
  state=$(field "$resp" state)
  case "$state" in COMPLETED|INFRA_ERROR|CANCELLED) break ;; esac
  sleep 1
done
outcome=$(field "$resp" outcome)
echo "run ${run}: ${state} ${outcome}"
[ "$outcome" = ORIGINAL_FAILURE ] || die "expected ORIGINAL_FAILURE (double charge), got '${state} ${outcome}'"

say "Reducing the fault set (ddmin)"
resp=$(curl -s -X POST "${api}/api/runs/${run}/reduce" -H 'Content-Type: application/json' -d '{"algorithm":"ddmin"}')
accepted=$(printf '%s' "$resp" | tr -d '\n' | sed -n 's/.*"accepted_intervention_ids":\[\([^]]*\)\].*/\1/p')
echo "minimal fault set: [${accepted}]  stop reason: $(field "$resp" stop_reason)"

cat <<MSG

Done. The double charge was reproduced and reduced to its minimal cause.

  Web UI:          http://localhost:${REPRO_WEB_PORT:-8080}
  API:             ${api}
  Evidence export: curl -s ${api}/api/runs/${run}/export
  Your own system: docs/QUICKSTART.md, section "Connect your own system"
  Stop the stand:  ${compose[*]} down
MSG
