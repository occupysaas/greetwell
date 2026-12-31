#!/usr/bin/env bash
# Usage: scripts/screenshots.sh
# Makes the pictures of README.md in docs/images again, from a new database with made-up
# customers of a bike shop. It uses the database container of test-local.sh, and deletes its
# own database at the end. Look at the pictures before committing them.
set -euo pipefail
cd "$(dirname "$0")/.."
name=greetwell_screenshots port=${E2E_PORT:-18598}
db() { docker exec -i greetwell-test-db psql -v ON_ERROR_STOP=1 -qAtU postgres "$@"; }
docker exec greetwell-test-db true || { echo "Run scripts/test-local.sh go first. It starts the database."; exit 1; }
[ "$(db -c "SELECT count(*) FROM pg_database WHERE datname = '$name'")" = 0 ] || { echo "There is a database $name already."; exit 1; }
work=$(mktemp -d) server=
finish() {
	[ -z "$server" ] || kill "$server" 2>/dev/null || true
	wait 2>/dev/null || true
	db -c "DROP DATABASE IF EXISTS $name WITH (FORCE)" 2>/dev/null
	rm -rf "$work"
}
trap finish EXIT
db -c "CREATE DATABASE $name"
export GREETWELL_DATABASE_URL=postgres://postgres:local@127.0.0.1:${TEST_DB_PORT:-55891}/$name GREETWELL_ADDR=127.0.0.1:$port
(cd web && npm run -s build >/dev/null)
go build -o "$work/greetwell" ./cmd/greetwell
export PASSWORD='only for the pictures'
"$work/greetwell" add-user -email ada@example.com -name "Ada Bello" -admin <<<"$PASSWORD" >/dev/null
for person in "mei Mei Tanaka" "jonas Jonas Weber"; do
	"$work/greetwell" add-user -email "${person%% *}@example.com" -name "${person#* }" <<<"$PASSWORD" >/dev/null
done
"$work/greetwell" >"$work/log" 2>&1 &
server=$!
until curl -fs "http://$GREETWELL_ADDR/healthz" >/dev/null; do kill -0 "$server" || { cat "$work/log"; exit 1; }; sleep 0.2; done
mkdir -p docs/images
export DATABASE=$name
(cd web && node scripts/screenshots.mjs "http://$GREETWELL_ADDR" ../docs/images)
