# L1: Releases, upgrade and backup, implementation plan

**Goal:** a company installs a release, checks that it is ours, upgrades it, and gets everything back from an encrypted
backup, without the customers who were deleted since.

**Architecture:** SereneHR's workflow, scripts and `internal/backup` at `ff16b8d`, with Greetwell's names. New here is the list
of deleted contacts: a view `deleted_contacts` on the log, `backup.sh` keeps its ids beside the backups, and `restore.sh`
gives them to `greetwell delete-contacts`.

**Spec:** [L1 design](../specs/2026-12-30-l1-release-pipeline-design.md)

## Decisions

- `backup.sh` makes the copy first and the list second. A contact who is deleted in between is in both, and goes on restoring.
  Both get their names only when both are whole.
- The list ends with a line `# 12 contacts`, so that a list cut short is noticed. `restore.sh` checks it before it changes anything.
- `delete-contacts -restored` also drops emails to teammates that waited when the backup was made: most were sent since.
  Emails about news older than a day never go out anyway, and nothing is sent to customers yet (E1).
- The upgrade check compares answers of the API. The restore check restores a backup from before a merge and two deletions,
  and compares it with the answers after them.
- Screenshots come from a script that fills an empty database with made-up people, so they can be made again.

## Review focus

- A backup that looks good and isn't, or that has something readable.
- A restore that changes a database with something in it.
- A deleted contact who comes back: merged ones, a list that is missing, cut short or from another place.
- A private key in a log, a list of programs or a file.
- A workflow step that publishes before the approval, or has more rights than it needs.

## Tasks

- [x] **1. Backups:** `internal/backup`, the commands, `delete-contacts`, the view, tests.
- [x] **2. Scripts:** `backup.sh`, `restore.sh`, `smoke-backup.sh`, the service `backup` in `compose.yaml`.
- [x] **3. Upgrade:** `smoke-upgrade.sh`, `upgrade-from.sh` and its test.
- [x] **4. Release:** `release.yml`, `build-release.sh`, `release-text.sh`, jobs in `ci.yml`, settings on GitHub.
- [x] **5. Screenshots:** the script, five pictures, the README.
- [x] **6. Documents:** install, backup, upgrade, privacy, RELEASING, CHANGELOG, decisions, NOTICE, roadmap.
