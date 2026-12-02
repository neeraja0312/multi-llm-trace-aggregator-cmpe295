#!/usr/bin/env bash
# Apply contracts/schema/cluster/*.sql in order, through one node. ON CLUSTER spreads it to all four.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
for f in "$here"/../../contracts/schema/cluster/*.sql; do
  echo "applying $(basename "$f")"
  docker compose -f "$here/docker-compose.yml" exec -T ch-s1-r1 clickhouse-client --multiquery < "$f"
done
