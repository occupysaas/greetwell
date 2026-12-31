#!/usr/bin/env bash
# Usage: restore.sh <file> [list of deleted contacts | --without-list]
# Restores a backup from backup.sh into an empty database, and asks for the
# private key. Run it in the folder with compose.yaml, before Greetwell starts there
# for the first time. It never replaces what a database has. Then it deletes the contacts
# again that are in the list, by default greetwell-deleted.txt beside the backup. Take the
# newest list that you have. See docs/backup.md.
set -euo pipefail

file=${1:?usage: restore.sh <file> [list | --without-list]}
[ -r "$file" ] || { echo "$file can't be read" >&2; exit 1; }
list=${2:-$(dirname -- "$file")/greetwell-deleted.txt}
if [ "$list" = --without-list ]; then
	list=/dev/null
elif [ ! -r "$list" ]; then
	echo "$list is missing. Without it, contacts that were deleted come back. Get the newest one from your backups, or use --without-list" >&2
	exit 1
elif [ "$(tail -n 1 -- "$list")" != "# $(grep -cE '^[0-9a-f]{24}$' -- "$list" || true) contacts" ] || [ "$(grep -cvE '^[0-9a-f]{24}$' -- "$list")" != 1 ]; then
	echo "$list is damaged or incomplete. Nothing was changed" >&2
	exit 1
fi
[ ! -t 0 ] || printf 'Private key: ' >&2
# Skips empty lines, which are easily copied along.
key=
while [ -z "${key//[[:space:]]/}" ]; do
	IFS= read -rs key || [ -n "$key" ] || { echo "There is no private key" >&2; exit 1; }
done
[ ! -t 0 ] || echo >&2

# The key goes through a pipe, so that no list of programs shows it.
copy() {
	{ printf '%s\n' "$key" && cat -- "$file"; } | docker compose run --rm -T backup decrypt
}
db() { docker compose exec -T db "$@"; }

echo "Checking the whole backup" >&2
copy >/dev/null || { echo "Nothing was changed" >&2; exit 1; }

docker compose up -d db >&2
for try in {1..60}; do
	db pg_isready -q -h 127.0.0.1 -U greetwell </dev/null && break
	[ "$try" != 60 ] || { echo "The database doesn't start" >&2; exit 1; }
	sleep 1
done
tables=$(db psql -U greetwell -qAt -v ON_ERROR_STOP=1 -c "SELECT count(*) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')" </dev/null)
[ "$tables" = 0 ] ||
	{ echo "This database isn't empty, so nothing was changed. docs/backup.md says how to keep it aside" >&2; exit 1; }

echo "Restoring" >&2
copy | db pg_restore -U greetwell -d greetwell --no-owner --exit-on-error --single-transaction ||
	{ echo "It failed, and the database is still empty" >&2; exit 1; }

echo "Deleting contacts again that were deleted since" >&2
docker compose run --rm -T greetwell delete-contacts -restored <"$list" >&2 ||
	{ echo "The backup is restored, but contacts that were deleted are still in it. Don't start Greetwell yet. Try this again: docker compose run --rm -T greetwell delete-contacts -restored <$list" >&2; exit 1; }
echo "Done. Start Greetwell with: docker compose up -d --no-build" >&2
