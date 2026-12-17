#!/usr/bin/env bash
set -Eeuo pipefail

: "${PGHOST:?PGHOST is required}"
: "${PGDATABASE:?PGDATABASE is required}"
: "${PGUSER:?PGUSER is required}"
: "${PGPASSWORD:?PGPASSWORD is required}"
PGPORT="${PGPORT:-5432}"
export PGHOST PGPORT PGDATABASE PGUSER PGPASSWORD
export PGCONNECT_TIMEOUT=10
export HOME=/tmp

MIGRATIONS_DIR="${MIGRATIONS_DIR:-/migrations}"
LOCK_KEY="${MIGRATIONS_LOCK_KEY:-815001}"

PSQL=(psql -v ON_ERROR_STOP=1 -qtA --no-psqlrc)

log() { printf '%s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*"; }

case "$PGDATABASE" in
  postgres|template0|template1)
    log "ERROR: refusing to migrate system database '${PGDATABASE}'"
    exit 1
    ;;
esac

for i in $(seq 1 30); do
  if pg_isready -h "$PGHOST" -p "$PGPORT" -U "$PGUSER" -d "$PGDATABASE" >/dev/null 2>&1; then
    break
  fi
  log "waiting for postgres ${i}/30"
  sleep 2
done
pg_isready -h "$PGHOST" -p "$PGPORT" -U "$PGUSER" -d "$PGDATABASE" >/dev/null

for i in $(seq 1 30); do
  if ls "$MIGRATIONS_DIR"/*.sql >/dev/null 2>&1; then
    break
  fi
  log "waiting for migrations to appear in ${MIGRATIONS_DIR} ${i}/30"
  sleep 2
done
if ! ls "$MIGRATIONS_DIR"/*.sql >/dev/null 2>&1; then
  log "ERROR: no .sql files in ${MIGRATIONS_DIR} after 60s"
  ls -la "$MIGRATIONS_DIR" || true
  exit 1
fi

"${PSQL[@]}" <<'SQL'
CREATE TABLE IF NOT EXISTS schema_migrations (
    version     TEXT        PRIMARY KEY,
    checksum    TEXT        NOT NULL,
    applied_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    duration_ms INTEGER
);
SQL

shopt -s nullglob
files=("$MIGRATIONS_DIR"/*.sql)
if [ "${#files[@]}" -eq 0 ]; then
  log "ERROR: no migrations found in ${MIGRATIONS_DIR}"
  exit 1
fi

applied_now=0
for file in $(printf '%s\n' "${files[@]}" | sort); do
  base=$(basename "$file")
  if [[ ! "$base" =~ ^[0-9]{4}_[a-z0-9_]+\.sql$ ]]; then
    log "ERROR: invalid migration name '${base}' (expected NNNN_snake_case.sql)"
    exit 1
  fi
  version="${base%.sql}"
  checksum=$(sha256sum "$file" | cut -d' ' -f1)

  prev=$("${PSQL[@]}" -v v="$version" <<'SQL'
SELECT checksum FROM schema_migrations WHERE version = :'v';
SQL
)
  if [ -n "$prev" ]; then
    if [ "$prev" != "$checksum" ]; then
      log "ERROR: checksum drift for ${version}. Applied migration was modified. Create a new migration instead."
      exit 1
    fi
    log "skip   ${version}"
    continue
  fi

  log "apply  ${version}"
  started=$(date +%s%3N)
  "${PSQL[@]}" -v v="$version" -v c="$checksum" -v f="$file" -v lock="$LOCK_KEY" <<'SQL'
BEGIN;
SELECT pg_advisory_xact_lock(:lock);
SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = :'v')::text AS already \gset
\if :already
  ROLLBACK;
\else
  \i :f
  INSERT INTO schema_migrations (version, checksum) VALUES (:'v', :'c');
  COMMIT;
\endif
SQL
  finished=$(date +%s%3N)
  "${PSQL[@]}" -v v="$version" -v ms="$((finished - started))" <<'SQL'
UPDATE schema_migrations SET duration_ms = :ms WHERE version = :'v';
SQL
  applied_now=$((applied_now + 1))
done

log "done: ${applied_now} applied, ${#files[@]} total"
"${PSQL[@]}" <<'SQL'
SELECT version || '  ' || applied_at || '  ' || COALESCE(duration_ms::text, '-')
FROM schema_migrations ORDER BY version;
SQL
