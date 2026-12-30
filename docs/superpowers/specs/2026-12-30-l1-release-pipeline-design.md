# L1: Releases, upgrade and backup, design

- **Issue:** [#41](https://github.com/occupysaas/greetwell/issues/41)
- **Status:** Approved by the maintainer on 2026-12-30, with the three proposals below and screenshots in the README.
- **Source:** SereneHR's release pipeline and backups at `ff16b8d`, which came from Gidora's. It published
  `v0.1.0-rc.1` with them. NOTICE will record what is copied.

## Goal

A company installs a released version, checks that it is ours, moves to the next one without losing anything, and gets
everything back after a broken disk. Nobody who finds a backup can read it. A customer who was deleted doesn't come back
with it.

## What there is now

`compose.yaml` names a released image, but none exists. The database is updated when the server starts, only forward, and
an older server refuses a newer database. There are no backups.

**A gap in A2:** after restoring a backup, deleted contacts have to be deleted again. Their ids are only in the server's
output. Docker throws that output away when it replaces the container, which every upgrade does. So
most people wouldn't have the ids when they need them. Point 9 fixes this.

## Decisions for the maintainer

1. **How can one install 0.1.0?** (The brief's question.) Proposed: with Docker Compose, for amd64 and arm64, and as a
   single program for Linux and macOS for people with their own PostgreSQL 18. Not for Windows, where only Docker is an
   option, and no Helm chart. The cost: companies on Kubernetes write their own files.
2. **Are backups always encrypted?** Proposed: yes. `backup.sh` refuses to work without a key. A backup has every
   customer's messages. The cost: whoever loses the private key can't open their backups, and we can't help.
3. **Are deleted contacts deleted again after a restore?** Proposed: yes, by `restore.sh` itself, from a small file with
   nothing but ids that `backup.sh` keeps beside the backups. The cost: one more file to copy to the other computer. If it
   is missing, `restore.sh` stops and asks for it, unless one says to go on without it.

## Approaches

**Releases**

- **Copy the siblings' workflow (proposed).** It has published releases, and waits for the maintainer before anything is public.
- A tool such as GoReleaser. One more program that may publish, for what a short script does.

**Encryption**

- **[age](https://age-encryption.org), built into `greetwell` (proposed).** The key on the server can only make backups.
  Opening them needs another key, which is kept elsewhere. The format is open. The library has the BSD-3-Clause licence,
  which our rules allow.
- A password. It would have to be on the server, beside what it protects.

**Remembering who was deleted**

- **A file of ids beside the backups (proposed).** It comes from the log, which has them already.
- The server's output, as now. It is lost with the container.
- Deleting inside old backups. They are encrypted, and the server can't open them.

## Releases

1. The maintainer pushes a tag such as `v0.1.0-rc.1`. Its commit must be on `main`, and `CHANGELOG.md` must describe it.
2. The workflow runs all tests and security checks and builds the files. **Then it waits for the maintainer's approval.**
   Before that, nothing is public.
3. Then it publishes the image `ghcr.io/occupysaas/greetwell:<version>` and a GitHub release with the four programs,
   `compose.yaml`, `backup.sh`, `restore.sh` and checksums. There is no `latest`.
4. The image and every file get a signed proof that this workflow built them from this commit. `gh attestation verify`
   checks it. There is no signing key to keep or lose.
5. Previews are called `0.1.0-rc.1`. Later, `0.2.0` has new features and `0.1.1` only fixes.

## Backup

6. `greetwell backup-key` makes two keys. The private one goes into a password manager, the public one into the settings as
   `GREETWELL_BACKUP_KEY`. Several public keys are possible.
7. `backup.sh` copies the whole database, files included, and encrypts it on the way. Nothing readable touches the disk. A
   copy that failed halfway never looks like a good one.
8. `restore.sh` asks for the private key, checks the whole backup before it changes anything, and only restores into an empty
   database.
9. **Deleted contacts:** `backup.sh` also writes `greetwell-deleted.txt`: the ids of all contacts that were deleted, and of
   those that were merged into them before. It only ever adds to it. `restore.sh` deletes these ids again before it says that
   it is done, and before anyone can sign in. The log says that the command line did it.
   - The file has ids for longer than the log, which forgets after two years. An id that no backup has any more does no harm.
   - Contacts that were deleted after the last backup are not in it. The server's output stays for these, and
     `greetwell delete-contacts` reads ids from there too. If the old database still works, `backup.sh` can be run once
     more before restoring.
10. Emails that wait to be sent, and the times of response targets, come back as they were. Old notifications
    could be sent again. The build looks at each of these jobs, and restoring must not send old emails to anyone.

## Upgrade

11. The steps: read the changelog, make a backup, change the version, start. The only way back is the backup with the old version.
12. Every release can go straight to every later one. A preview can go to the next previews and to its release.

## Documents

- `docs/install.md`, `docs/backup.md`, `docs/upgrade.md`, and `RELEASING.md` for the maintainer.
- `docs/privacy.md` gets the new way to delete contacts again, instead of the commands with an API token.
- `README.md` says how to install a release, once there is one. Its status is out of date and gets corrected.

## Checks in CI

- **Upgrade:** start each earlier release with its own `compose.yaml`, fill it with made-up customers and conversations,
  upgrade it, and compare what an administrator and a teammate with fewer rights get. Until there is a release, it starts from the
  commit where A2 merged, `612df79`.
- **Restore:** back that up, delete a contact and one that was merged, restore the older backup into a new installation, and compare. The
  deleted ones must be gone, with their texts and files, and the log still can't be changed.
- **Failures:** a wrong key, a changed byte, a file cut short, a database that isn't empty, a copy that stops halfway, a missing or damaged
  list of ids. Each gives an error and changes nothing.
- **Release files** are built for each pull request, so that a release doesn't fail for the first time on its day.

Each is a job of its own under 15 minutes, and `gate` needs them.

## What it needs on GitHub

These are settings, not files. SereneHR has the same:

- An environment `production`, where the maintainer approves, and only for tags that start with `v`.
- A rule that only administrators make such tags, and one that nobody moves or deletes them.

After the first release, the maintainer makes the image public once, on GitHub's website.

## Out of scope

- Publishing a version. The first preview needs its own yes, and 0.1.0 is L3.
- Hosting, a timetable for backups inside Greetwell, and sending them to a storage service. The guide uses the computer's own timetable.
- Backups of single hours. PostgreSQL's own ways to do that work with Greetwell, but we don't describe them.
- Moving to a new major version of PostgreSQL.

## Known limits

- What was written after the last backup is lost, usually up to a day.
- Conversations and texts that were deleted one by one come back with an old backup. Only contacts are deleted again.
- A backup is as large as the database, with all files. Very large ones take long.
- macOS warns about the programs, because Apple hasn't signed them.
