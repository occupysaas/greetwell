#!/usr/bin/env bash
# Usage: scripts/upgrade-from.sh < versions
# Reads the versions that are out, one on each line, and prints those that CI upgrades
# from, as JSON: every release, and the previews of what isn't released yet.
set -euo pipefail
# While nothing is out, it is the commit where the log, export and deletion merged.
jq -Rnc --arg start 612df79d72cbf5302764fb60db98acc29096a56a '
	[inputs | select(. != "")] as $all
	| ($all | map(select(contains("-") | not))) as $releases
	| $all | map(select((contains("-") | not) or (split("-")[0] as $of | $releases | index($of) | not)))
	| if . == [] then [$start] else . end'
