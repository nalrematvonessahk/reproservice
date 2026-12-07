#!/usr/bin/env bash
# Starts the Docker Compose stand with FR07 image-digest checking enabled.
#
# A plain `docker compose up` works too, but then the controller does not know which
# images the stand runs and cannot refuse a scenario recorded against other images.
# This script builds the images, reads the image id of every service and passes them
# to the controller as STAND_IMAGE_DIGESTS (a JSON object service -> image id).
#
# Usage: scripts/stand-up.sh            (from the repository root)
set -euo pipefail

COMPOSE=(docker compose -f deploy/docker-compose.yml)

"${COMPOSE[@]}" build
"${COMPOSE[@]}" up --no-start

json="{"
sep=""
for svc in $("${COMPOSE[@]}" config --services); do
  [ "$svc" = web ] && continue  # the UI is not part of the stand environment (FR07)
  id=$("${COMPOSE[@]}" images -q "$svc" | head -n 1 | tr -d '\r')
  [ -n "$id" ] || continue
  json+="${sep}\"${svc}\":\"${id}\""
  sep=","
done
json+="}"

echo "STAND_IMAGE_DIGESTS=${json}"
STAND_IMAGE_DIGESTS="${json}" "${COMPOSE[@]}" up -d
