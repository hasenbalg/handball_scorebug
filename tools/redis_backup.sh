#!/usr/bin/env bash
# Portable snapshot of the scoreboard Redis (#62).
#
# AOF (appendfsync everysec) already protects the LIVE match against a
# crash; this script is for match ARCHIVES: run it after each period or
# at full time to keep a point-in-time copy of the official state.
#
# Usage:  tools/redis_backup.sh [output-dir]     (default: ./backups)
# Keeps the 20 most recent snapshots in the output dir.
set -euo pipefail

out_dir="${1:-backups}"
mkdir -p "$out_dir"
ts="$(date +%Y%m%d-%H%M%S)"
container_tmp="/tmp/scorebug-dump.$$.rdb"

# docker compose exec works for both `docker compose` and `docker-compose`
compose() {
    if docker compose version >/dev/null 2>&1; then
        docker compose "$@"
    else
        docker-compose "$@"
    fi
}

# redis-cli --rdb writes inside the redis container; copy it out after
compose exec -T redis redis-cli --rdb "$container_tmp" >/dev/null
compose cp "redis:$container_tmp" "$out_dir/scorebug-$ts.rdb"
compose exec -T redis rm -f "$container_tmp"
echo "snapshot: $out_dir/scorebug-$ts.rdb"

# prune old snapshots (keep newest 20)
ls -1t "$out_dir"/scorebug-*.rdb 2>/dev/null | tail -n +21 | while read -r f; do
    rm -f "$f"
done
