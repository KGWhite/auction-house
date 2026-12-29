#!/usr/bin/env bash
# make pg-upgrade: move the compose database from PostgreSQL 16 to 19 by dump
# and restore. Nothing is deleted:
#   - the dump stays in backups/ on the host
#   - the PostgreSQL 16 files stay in the pgdata volume, moved to 16/data
# If any step fails, the volume is put back the way it was.
set -euo pipefail
cd "$(dirname "$0")/.."

DC="docker compose"

# Runs a shell snippet on the whole pgdata volume, mounted at /var/lib/postgresql.
on_volume() { $DC run --rm --no-deps -T --entrypoint bash postgres -euc "cd /var/lib/postgresql; $1" </dev/null; }

state=$(on_volume '
  if [ -s PG_VERSION ]; then cat PG_VERSION
  elif [ -s 19/docker/PG_VERSION ]; then echo done
  else echo empty; fi')
case "$state" in
  16) ;;
  done) echo "The volume already holds a PostgreSQL 19 database; nothing to do."; exit 0 ;;
  empty) echo "The volume holds no database; just run 'make up'."; exit 0 ;;
  *) echo "Expected a PostgreSQL 16 volume, found version $state; nothing was changed." >&2; exit 1 ;;
esac

# Exact row count of every table, to compare both sides.
counts() {
  $DC exec -T "$1" sh -c 'psql -X -A -t -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <<'SQL'
SELECT table_schema || '.' || table_name || ' ' ||
       (xpath('/row/n/text()', query_to_xml(format('SELECT count(*) AS n FROM %I.%I', table_schema, table_name), false, true, '')))[1]::text
FROM information_schema.tables
WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema')
ORDER BY 1;
SQL
}

moved=0
rollback() {
  code=$?
  [ "$code" -eq 0 ] && return
  echo "Upgrade failed." >&2
  $DC rm -sf postgres postgres-16 >/dev/null 2>&1 || true
  if [ "$moved" = 1 ]; then
    on_volume '
      if [ -d 19 ]; then mv 19 "failed-19-$(date +%s)"; fi
      find 16/data -mindepth 1 -maxdepth 1 -exec mv -t . {} +
      rmdir 16/data 16' >&2 || { echo "Could not put the files back; they are in 16/data of the pgdata volume." >&2; return; }
  fi
  echo "The PostgreSQL 16 data is back in place." >&2
}
trap rollback EXIT
trap 'exit 130' INT TERM

echo "--- stopping the stack and dumping the PostgreSQL 16 database"
$DC --profile '*' down
$DC up -d --wait postgres-16
mkdir -p backups
dump="backups/pg16-$(date +%Y%m%d-%H%M%S).dump"
$DC exec -T postgres-16 sh -c 'pg_dump -Fc -U "$POSTGRES_USER" -d "$POSTGRES_DB"' </dev/null >"$dump"
before=$(counts postgres-16)
others=$($DC exec -T postgres-16 sh -c 'psql -X -A -t -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT datname FROM pg_database WHERE NOT datistemplate AND datname NOT IN (current_database(), '\''postgres'\'')"' </dev/null)
$DC rm -sf postgres-16

echo "--- keeping the old files in 16/data and restoring into PostgreSQL 19"
moved=1
on_volume '
  rmdir 19/docker 19 2>/dev/null || true # left behind when 19 refused to start on this volume
  mkdir -p 16/data; chown postgres:postgres 16 16/data; chmod 700 16/data
  find . -mindepth 1 -maxdepth 1 ! -name 16 -exec mv -t 16/data {} +'
$DC up -d --wait postgres
$DC exec -T postgres sh -c 'pg_restore --exit-on-error --single-transaction --no-owner -U "$POSTGRES_USER" -d "$POSTGRES_DB"' <"$dump"
$DC exec -T postgres sh -c 'vacuumdb --analyze-only -q -U "$POSTGRES_USER" -d "$POSTGRES_DB"' </dev/null

after=$(counts postgres)
if [ "$before" != "$after" ]; then
  echo "Row counts differ after the restore:" >&2
  diff <(echo "$before") <(echo "$after") >&2 || true
  exit 1
fi

echo "--- done; row counts match:"
echo "$after"
[ -z "$others" ] || echo "Not copied (only in the old files): $(echo $others)"
echo "Dump: $dump. Next: make up && make reconcile"
