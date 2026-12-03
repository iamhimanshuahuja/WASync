#!/usr/bin/env bash
# Applies supabase/migrations to a throwaway Postgres database and runs SQL tests.
# Needs a reachable Postgres (PG* env vars or local socket) with createdb rights.
set -euo pipefail
cd "$(dirname "$0")/.."
DB=wasync_test_$$
createdb "$DB"
trap 'dropdb --if-exists "$DB"' EXIT
psql -v ON_ERROR_STOP=1 -q -d "$DB" -f supabase/tests/stub_auth.sql
for f in supabase/migrations/*.sql; do psql -v ON_ERROR_STOP=1 -q -d "$DB" -f "$f"; done
for f in supabase/tests/*_test.sql; do psql -v ON_ERROR_STOP=1 -q -d "$DB" -f "$f"; done
