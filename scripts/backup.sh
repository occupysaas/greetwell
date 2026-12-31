#!/usr/bin/env bash
# Usage: backup.sh [folder]
# Writes an encrypted copy of the database into a folder, by default this one, and
# prints the name of the file. Beside it, it adds the ids of deleted contacts to
# greetwell-deleted.txt, so that restore.sh deletes them again. Run it where compose.yaml
# is. See docs/backup.md.
set -euo pipefail
umask 077

folder=${1:-.}
[ -d "$folder" ] || { echo "$folder isn't a folder" >&2; exit 1; }
file=$folder/greetwell-$(date -u +%Y-%m-%dT%H%M%SZ).backup
list=$folder/greetwell-deleted.txt
[ ! -e "$file" ] || { echo "$file exists already" >&2; exit 1; }
# With the process id, so that two backups at once don't write into the same file.
part=$file.$$.part ids=$list.$$.part
# A copy that failed halfway never gets the name of a good one.
trap 'rm -f -- "$part" "$ids"' EXIT

docker compose exec -T db pg_dump -U greetwell -Fc greetwell </dev/null |
	docker compose run --rm -T backup encrypt >"$part" ||
	{ echo "There is no new backup: see the message above" >&2; exit 1; }

# After the copy: whoever is deleted in between is in both, and goes when it is restored.
# The last line says how many, so that a list that was cut short is noticed.
docker compose exec -T db psql -U greetwell -d greetwell -qAt -v ON_ERROR_STOP=1 -c 'SELECT id FROM deleted_contacts' </dev/null >"$ids" ||
	{ echo "There is no new backup: the deleted contacts can't be read" >&2; exit 1; }
if [ -e "$list" ]; then
	[ "$(tail -n 1 -- "$list")" = "# $(grep -cE '^[0-9a-f]{24}$' -- "$list" || true) contacts" ] ||
		echo "Warning: $list was damaged. The new one has what is left of it, and who was deleted in the last two years. Compare it with an older copy" >&2
	grep -E '^[0-9a-f]{24}$' -- "$list" >>"$ids" || [ $? = 1 ] ||
		{ echo "There is no new backup: $list can't be copied" >&2; exit 1; }
fi
sort -u -o "$ids" "$ids"
echo "# $(wc -l <"$ids" | tr -d ' ') contacts" >>"$ids"
mv -- "$ids" "$list"
mv -- "$part" "$file"
printf '%s\n' "$file"
