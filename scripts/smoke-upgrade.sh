#!/usr/bin/env bash
# Usage: scripts/smoke-upgrade.sh <release or commit>
# Starts an earlier version with its own compose.yaml, fills it with made-up customers, upgrades
# it to this copy of the repository, and checks that everyone gets the same answers. Then it
# deletes customers, restores an encrypted backup from before that into a new installation, and
# checks that everyone gets what they got after the deletion. Needs Docker, curl
# and jq. It has its own project names and ports, and deletes all of it at the end.
set -euo pipefail
cd "$(dirname "$0")/.."

from=${1:?usage: smoke-upgrade.sh <release or commit>}
export COMPOSE_PROJECT_NAME=greetwell-upgrade GREETWELL_PORT=18593
site=http://127.0.0.1:$GREETWELL_PORT
work=$(mktemp -d)
mkdir "$work/old"
finish() {
	status=$?
	for project in greetwell-upgrade greetwell-restored; do
		[ "$status" = 0 ] || COMPOSE_PROJECT_NAME=$project docker compose logs --tail 50 || true
		COMPOSE_PROJECT_NAME=$project docker compose down --volumes || status=1
	done
	rm -rf "$work"
	exit "$status"
}
trap finish EXIT

healthy() { curl -sS --fail --retry 150 --retry-delay 1 --retry-all-errors "$site/healthz" >/dev/null 2>&1; }
sql() { docker compose exec -T db psql -U greetwell -qAt -v ON_ERROR_STOP=1 "$@"; }
# api <person> <method> <path> [body] sends a request as someone who signed in.
api() {
	printf '%s' "${4-}" | curl -sS --fail-with-body --max-time 60 -b "$work/$1.cookies" -c "$work/$1.cookies" \
		-X "$2" -H 'Content-Type: application/json' --data-binary @- "$site$3" ||
		{ echo; echo "$1 $2 $3 failed" >&2; return 1; }
}
sign_in() {
	api "$1" POST $own/session \
		"$(jq -n --arg email "$1@example.com" --arg password "$password" '{$email, $password}')" >/dev/null
}

people=(ada mei)
own=/api/greetwell/1
# snapshot <folder> keeps what each person gets for the same requests, also what is refused.
snapshot() {
	local who id path n
	for who in "${people[@]}"; do
		mkdir -p "$1/$who"
		{
			printf '%s\n' $own/{session,tokens,contacts,companies,people,roles,inbox-views,saved-replies,notifications,notifications/count,notification-settings,response-times} \
				$own/{"inbox?state=open","inbox?state=closed","inbox?state=snoozed&assignee=any","contacts?q=rosa","conversation-search?q=parcel","conversation-search?q=private"} \
				/{me,admins,teams,contacts,companies,conversations}
			[ -n "${skip_log-}" ] || printf '%s\n' "$own/log"
			for id in "${contacts[@]}"; do printf '%s\n' "$own/contacts/$id" "/contacts/$id" "/contacts/$id/"{notes,companies}; done
			for id in "${talks[@]}"; do printf '%s\n' "$own/inbox/$id" "/conversations/$id"; done
			for id in "${files[@]}"; do printf '%s\n' "$own/files/$id"; done
		} >"$1/$who/paths"
		n=0
		while read -r path; do
			n=$((n + 1))
			curl -sS --globoff --max-time 60 -b "$work/$who.cookies" -o "$1/$who/$n.json" -w '%{http_code}\n' "$site$path" >"$1/$who/$n.status"
			# A file isn't JSON. Its checksum is.
			jq -e . "$1/$who/$n.json" >/dev/null 2>&1 || sha256sum <"$1/$who/$n.json" | jq -R . >"$1/$who/$n.sum"
			[ ! -e "$1/$who/$n.sum" ] || mv "$1/$who/$n.sum" "$1/$who/$n.json"
		done <"$1/$who/paths"
	done
}
# compare <before> <after> prints everything that is gone or different. New fields in an answer
# are fine. If a new version adds to a list on purpose, such as a permission, say so here.
compare() {
	local who path n
	for who in "${people[@]}"; do
		n=0
		while read -r path; do
			n=$((n + 1))
			cmp -s "$1/$who/$n.status" "$2/$who/$n.status" ||
				echo "$who $path: status $(cat "$1/$who/$n.status") became $(cat "$2/$who/$n.status")"
			[ -s "$1/$who/$n.json" ] || continue
			jq -nr --arg where "$who $path" --slurpfile before "$1/$who/$n.json" --slurpfile after "$2/$who/$n.json" '
				def changes($b): . as $a |
					if type == "object" and ($b | type) == "object" then
						keys[] as $k | ".\($k)" + if $b | has($k) then $a[$k] | changes($b[$k]) else " is gone" end
					elif type == "array" and ($b | type) == "array" and length == ($b | length) then
						range(length) as $i | "[\($i)]" + ($a[$i] | changes($b[$i]))
					elif $a == $b then empty
					# New with reports and help center. Only administrators have them without being given them.
					elif ($where | startswith("ada ")) and ($a | type) == "array" and ($b | type) == "array" and $a - $b == [] and (($b - $a) - ["see_teammate_numbers", "write_help_center"]) == [] then empty
					else ": \($a | tojson | .[:300]) became \($b | tojson | .[:300])" end;
				# Every restart answers errors with another request_id, and what is deleted again is changed later.
				def steady: walk(if type == "object" then del(.request_id, .updated_at, .updatedAt, .last_used_at, .lastUsedAt) else . end);
				($before[0] | steady) | changes($after[0] | steady) | "\($where) \(.)"'
		done <"$1/$who/paths"
	done
}
same() {
	compare "$1" "$2" >"$work/changes"
	[ ! -s "$work/changes" ] || { echo "$(wc -l <"$work/changes") answers differ, of which some are:"; head -100 "$work/changes"; exit 1; }
}
echo "Start Greetwell $from"
if [[ $from =~ ^[0-9a-f]{40}$ ]]; then
	ref=$from version=old
else
	ref=v$from version=$from
fi
# CI has only the newest commit.
git rev-parse -q --verify "$ref^{commit}" >/dev/null || git fetch -q --depth 1 origin ${ref/#v/tag v}
git archive "$ref" | tar -x -C "$work/old"
(
	cd "$work/old"
	export GREETWELL_VERSION=$version
	if [ "$version" = old ]; then docker compose build --quiet greetwell; fi
	docker compose up -d --no-build
)
healthy
password=$(openssl rand -hex 16)
for who in "${people[@]}"; do
	admin=()
	[ "$who" != ada ] || admin=(-admin)
	(cd "$work/old" && GREETWELL_VERSION=$version docker compose run --rm -T greetwell add-user \
		-email "$who@example.com" -name "${who^}" "${admin[@]}" <<<"$password")
	sign_in "$who"
done

echo "Fill it"
person() { api ada POST /contacts "$1" | jq -r .id; }
rosa=$(person '{"email":"rosa@example.com","name":"Rosa Diaz","phone":"+15550142"}')
kim=$(person '{"external_id":"kim-1","name":"Kim Lee"}')
omar=$(person '{"email":"omar@example.com","name":"Omar Haddad"}')
lead=$(person '{"role":"lead","name":"Someone from the website"}')
contacts=("$rosa" "$kim" "$omar" "$lead")
firm=$(api ada POST $own/companies '{"companyId":"lake","name":"Lake Bikes"}' | jq -r .id)
api ada POST "/contacts/$rosa/companies" "{\"id\":\"$firm\"}" >/dev/null
api ada POST "/contacts/$rosa/notes" '{"body":"Rosa likes to be called"}' >/dev/null

role=$(api ada POST $own/roles '{"name":"Own only","conversations":"own","permissions":["write_conversations","see_contacts"]}' | jq -r .id)
number=$(api ada GET "$own/people?q=mei" | jq -r '.people[0].id')
api ada PUT "$own/people/$number" "{\"name\":\"Mei Tanaka\",\"administrator\":false,\"active\":true,\"role\":\"$role\"}" >/dev/null
api ada POST $own/teams "{\"name\":\"Desk\",\"distribution\":\"manual\",\"members\":[\"$number\"]}" >/dev/null
api ada POST $own/saved-replies '{"name":"Hours","text":"We are open from 9 to 5.","shared":true}' >/dev/null

begin() { api ada POST /conversations "{\"from\":{\"type\":\"user\",\"id\":\"$1\"},\"body\":\"$2\"}" | jq -r .conversation_id; }
say() { api ada POST "/conversations/$1/$2" "$3" >/dev/null; }
alone=$(begin "$rosa" "Where is my parcel?") shared=$(begin "$kim" "Our order") mine=$(begin "$omar" "A flat tyre")
leads=$(begin "$lead" "Do you repair scooters?")
talks=("$alone" "$shared" "$mine" "$leads")
label=$(printf 'A label' | base64)
say "$alone" reply "{\"message_type\":\"comment\",\"type\":\"admin\",\"admin_id\":\"1\",\"body\":\"On its way\",\"attachment_files\":[{\"name\":\"label.txt\",\"content_type\":\"text/plain\",\"data\":\"$label\"}]}"
say "$alone" reply '{"message_type":"note","type":"admin","admin_id":"1","body":"A private note about the parcel"}'
say "$shared" customers "{\"admin_id\":\"1\",\"customer\":{\"intercom_user_id\":\"$rosa\"}}"
say "$shared" reply "{\"message_type\":\"comment\",\"type\":\"user\",\"intercom_user_id\":\"$rosa\",\"body\":\"Rosa was here\",\"attachment_files\":[{\"name\":\"rosa.txt\",\"content_type\":\"text/plain\",\"data\":\"$label\"}]}"
# Mei's role sees their own conversations and those that nobody has.
say "$alone" parts '{"message_type":"assignment","type":"admin","admin_id":"1","assignee_id":"1"}'
say "$mine" parts "{\"message_type\":\"assignment\",\"type\":\"admin\",\"admin_id\":\"1\",\"assignee_id\":\"$number\"}"
say "$leads" parts '{"message_type":"close","type":"admin","admin_id":"1"}'
mapfile -t files < <(docker compose exec -T db psql -U greetwell -qAt -c "SELECT id FROM conversation_files ORDER BY part_id" </dev/null)
[ "${#files[@]}" = 2 ]
token=$(api ada POST $own/tokens '{"name":"Script"}' | jq -r .token)

snapshot "$work/before"
# Otherwise the comparison would be about error messages.
if grep -vx 200 "$work"/before/ada/*.status; then echo "Ada was refused something"; exit 1; fi
grep -q "private note" "$work"/before/ada/*.json
# Mei sees their own conversation, and not the one that Ada has.
grep -q "flat tyre" "$work"/before/mei/*.json
if grep -q "Where is my parcel" "$work"/before/mei/*.json; then echo "Mei sees too much"; exit 1; fi
echo "Kept $(cat "$work"/before/*/paths | wc -l) answers"

echo "Upgrade to this version"
export GREETWELL_VERSION=upgrade
docker compose build --quiet greetwell
docker compose up -d --no-build
healthy
snapshot "$work/after"
same "$work/before" "$work/after"
curl -sS --fail -H "Authorization: Bearer $token" "$site/contacts/$rosa" | jq -e '.name == "Rosa Diaz"' >/dev/null
echo "Everyone gets the same answers, with the sessions and tokens from before"

echo "Back up, delete customers, and restore the backup into a new installation"
keys=$(docker compose run --rm -T backup backup-key)
GREETWELL_BACKUP_KEY=$(grep '^age1' <<<"$keys")
export GREETWELL_BACKUP_KEY
file=$(./scripts/backup.sh "$work")
api ada POST /contacts/merge "{\"from\":\"$lead\",\"into\":\"$omar\"}" >/dev/null
for id in "$rosa" "$omar"; do api ada DELETE "/contacts/$id" >/dev/null; done
# The log says who deleted them: here it was Ada, there it is the command line.
skip_log=1
snapshot "$work/kept"
[ "$(grep -lx 404 "$work"/kept/ada/*.status | wc -l)" -ge 6 ]
sleep 1 # the name has the second
./scripts/backup.sh "$work" >/dev/null
[ "$(tail -n 1 "$work/greetwell-deleted.txt")" = "# 3 contacts" ]
docker compose stop

export COMPOSE_PROJECT_NAME=greetwell-restored GREETWELL_PORT=18594
site=http://127.0.0.1:$GREETWELL_PORT
grep '^AGE-SECRET-KEY-' <<<"$keys" | ./scripts/restore.sh "$file"
docker compose up -d --no-build
healthy
snapshot "$work/restored"
same "$work/kept" "$work/restored"
if docker compose exec -T db pg_dump -U greetwell greetwell </dev/null | grep -iE 'rosa|omar|15550142|scooters'; then echo "Something of a deleted customer came back"; exit 1; fi
if sql -c "DELETE FROM log" 2>"$work/refused"; then echo "The log can be changed"; exit 1; fi
grep -q "can't be changed" "$work/refused"
person '{"email":"new@example.com"}' >/dev/null
echo "All good"
