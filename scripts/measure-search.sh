#!/usr/bin/env bash
# Usage: scripts/measure-search.sh [messages]
# Fills a new database with made-up conversations, a million messages if not told otherwise,
# and times searches of the real server. It uses the database container of test-local.sh, and
# deletes its own database at the end. This is no test: how fast it is depends on the computer.
set -euo pipefail
cd "$(dirname "$0")/.."
messages=${1:-1000000}
name=measure_search port=${E2E_PORT:-18597}
db() { docker exec -i greetwell-test-db psql -v ON_ERROR_STOP=1 -qAtU postgres "$@"; }
work=$(mktemp -d) server=
finish() {
	[ -z "$server" ] || kill "$server" 2>/dev/null || true
	wait 2>/dev/null || true
	db -c "DROP DATABASE IF EXISTS $name WITH (FORCE)" 2>/dev/null
	rm -rf "$work"
}
trap finish EXIT
docker exec greetwell-test-db true || { echo "Run scripts/test-local.sh go first. It starts the database."; exit 1; }
[ "$(db -c "SELECT count(*) FROM pg_database WHERE datname = '$name'")" = 0 ] || { trap - EXIT; echo "There is a database $name already."; exit 1; }
db -c "CREATE DATABASE $name"
export GREETWELL_DATABASE_URL=postgres://postgres:local@127.0.0.1:${TEST_DB_PORT:-55891}/$name GREETWELL_ADDR=127.0.0.1:$port
go build -o "$work/greetwell" ./cmd/greetwell
password='measure this please'
printf %s "$password" | "$work/greetwell" add-user -email ada@example.com -name Ada -admin >/dev/null
printf %s "$password" | "$work/greetwell" add-user -email mei@example.com -name Mei >/dev/null
"$work/greetwell" >"$work/log" 2>&1 &
server=$!
until curl -fs "http://$GREETWELL_ADDR/healthz" >/dev/null; do kill -0 "$server" || { cat "$work/log"; exit 1; }; sleep 0.2; done

# Few words are in most messages, and most words in few, as in real languages.
python3 - "$work" <<'PY'
import random, sys
r = random.Random(1)
parts = "ka lo mi ter san ven dor pel ri us bra ne tos qui fal ge hun ly ex op".split()
with open(sys.argv[1] + "/words", "w") as f:
    for n in range(50000):
        f.write("".join(r.choice(parts) for _ in range(2 + n % 3)) + "\n")
PY
talks=$((messages / 5))
db $name <<SQL
SET session_replication_role = replica;
INSERT INTO conversations (delivered_as, state, title, active_at, created_at)
	SELECT 'customer_initiated', CASE WHEN n % 20 = 0 THEN 'open' ELSE 'closed' END, NULL, now() - n * interval '5 minutes', now() - n * interval '5 minutes' FROM generate_series(1, $talks) n;
INSERT INTO conversation_words SELECT id, '' FROM conversations;
SQL
for part in 0 1 2 3; do
	python3 - "$work/words" $part "$messages" $talks <<'PY' | db $name -c "SET session_replication_role = replica" -c "COPY conversation_parts (conversation_id, kind, public, author_type, body, body_text, state) FROM STDIN" &
import random, sys
part, messages, talks = map(int, sys.argv[2:])
r = random.Random(part)
words = open(sys.argv[1]).read().split()
for n in range(part, messages, 4):
    text = " ".join([words[int(50000 ** r.random()) - 1] for _ in range(25 + n % 10)])
    print(1 + n % talks, "source" if n < talks else "note", "t" if n < talks else "f", "bot", text, text, "open", sep="\t")
PY
done
wait -n; wait -n; wait -n; wait -n
SECONDS=0
for part in 0 1 2 3; do
	db $name -c "SET session_replication_role = replica; SELECT count(rebuild_words(conversation_id)) FROM conversation_words WHERE conversation_id % 4 = $part" >/dev/null &
done
wait -n; wait -n; wait -n; wait -n
echo "Collecting the words took $SECONDS seconds with 4 connections."
# Mei sees only 40 old conversations.
db $name <<SQL
UPDATE conversations SET assignee = 2 WHERE id > $talks - 40;
UPDATE conversations SET assignee = 1 WHERE id <= $talks - 40;
UPDATE roles SET conversations = 'own';
VACUUM ANALYZE;
SELECT relname || ': ' || pg_size_pretty(pg_table_size(oid)) FROM pg_class WHERE relname IN ('conversation_parts', 'conversation_words', 'conversation_words_words') ORDER BY 1;
SQL
for who in ada mei; do
	curl -fs -c "$work/$who" -H 'Content-Type: application/json' -d "{\"email\":\"$who@example.com\",\"password\":\"$password\"}" "http://$GREETWELL_ADDR/api/greetwell/1/session" >/dev/null
done
word() { sed -n "$1p" "$work/words"; }
echo "Seconds for the second of two searches, the status and how many were found:"
search() {
	for who in ada mei; do
		for _ in 1 2; do
			took=$(curl -s -b "$work/$who" -o "$work/found" -w '%{time_total} %{http_code}' -G --data-urlencode "q=$2" "http://$GREETWELL_ADDR/api/greetwell/1/conversation-search")
		done
		printf '%-34s %s  %s  %s\n' "$1" "$who" "$took" "$(grep -o '"activeAt"' "$work/found" | wc -l)"
	done
}
search "in most messages" "$(word 1)"
search "common" "$(word 20)"
search "in one of 300 messages" "$(word 4000)"
search "rare" "$(word 40000)"
search "nowhere" zzzzqq
search "one letter" k
search "two common ones" "$(word 1) $(word 20)"
search "common and rare" "$(word 1) $(word 40000)"
search "ten common ones" "$(sed -n 1,10p "$work/words" | tr '\n' ' ')"
