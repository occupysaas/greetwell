# Backups

A backup is one encrypted file with the whole database: customers, conversations, private notes, files, accounts and
the log. `backup.sh` and `restore.sh` come with each release, and are in `scripts/` here. Put them
beside `compose.yaml` and run them there. After downloading them: `chmod +x backup.sh restore.sh`.

The database holds the [widget signing secrets](widget-identity.md) in full. Anyone who can read the database or
a decrypted backup can sign tokens for any user. Protect the backup key separately. After a restore, check
**Team → Widget** before reopening the site. Delete any retired or leaked secrets the backup brought back.

## Once: make a key

```bash
docker compose run --rm backup backup-key
```

It is important to write `backup` first: what this service prints is in no log.

- Put the **private key** into a password manager, or print it. Don't keep it on this server.
  **Without it nobody can open a backup. We can't either.**
- Put the **public key** into `.env`:

  ```bash
  echo 'GREETWELL_BACKUP_KEY=age1...' >> .env
  ```

Two people can each have a key: write both public keys with a comma between them. Either private
key opens a backup.

## Each night

`./backup.sh /path/to/backups` writes a file such as `greetwell-2026-12-30T020000Z.backup`. If
something fails, it says so and leaves no file.

Beside it, `greetwell-deleted.txt` has the ids of the contacts that you deleted, and nothing else about them. `restore.sh`
needs it, so that these customers don't come back with an old backup. It only grows: never delete or change it.

Let the computer run it, for example with `crontab -e`. This also deletes backups after 30 days,
but only when a new one was made. You get an email only if something is written, such as an error:

```cron
MAILTO=you@example.com
0 2 * * * cd /srv/greetwell && ./backup.sh /srv/backups >/dev/null && find /srv/backups -name 'greetwell-*.backup' -mtime +30 -delete
```

Then **copy the files to another computer or storage,** also `greetwell-deleted.txt`, which is new each time. A backup beside the
database burns with it.

Backups have customers' data for as long as you keep them, also of those you deleted since.

## Restore

**On another computer,** use a new, empty folder with the `compose.yaml` and `restore.sh` of the version
that made the backup, or a later one. Put your settings into `.env`, also `GREETWELL_VERSION`, but don't
start Greetwell yet:

Put the newest `greetwell-deleted.txt` beside the backup, also if the backup is older.

```bash
./restore.sh greetwell-2026-12-30T020000Z.backup   # asks for the private key
docker compose up -d --no-build
```

It checks both files first, and only restores into an empty database. Then it deletes the contacts in `greetwell-deleted.txt`
again. If the list is lost, `./restore.sh <file> --without-list` goes on without it, and they come back.

**Customers whom you deleted after the last backup** aren't in the list. If the old database still works, run `backup.sh` once
more before you restore. Otherwise the [server's output](privacy.md#backups) may have their ids.

An old backup also brings back accounts, access and tokens that were removed since. Go through
them before you let people in: under **Team**, and `greetwell deactivate-user` for people who left. Conversations and
texts that were deleted one by one come back too. Emails to your team that waited in the backup aren't sent.

### Try it now and then

A backup that was never restored is only a hope. Try it on another computer if you can. In a second
folder on the same computer, **first give the copy a name of its own.** Without it, both folders use the
same database, and the last command below would delete the real one:

```bash
echo COMPOSE_PROJECT_NAME=greetwell-try >> .env
echo GREETWELL_PORT=8081 >> .env
```

Then restore as above, and look around at <http://127.0.0.1:8081>. To delete the copy:

```bash
docker compose -p greetwell-try down --volumes
```

### Where there is a database already

To go back to an older day in the folder that you always use, keep today's database aside first. The first line brings
`greetwell-deleted.txt` up to date:

```bash
./backup.sh /path/to/backups
docker compose stop greetwell
docker compose exec db psql -U greetwell -d postgres -c 'ALTER DATABASE greetwell RENAME TO before'
docker compose exec db psql -U greetwell -d postgres -c 'CREATE DATABASE greetwell'
```

Then run `restore.sh` and start Greetwell, as above. When all is well, `DROP DATABASE before` in the same way deletes it for good.

## What isn't in it

The settings in `.env`, such as the secret for single sign-on, and the private key. Keep both in a
password manager.

## Without Docker

```bash
set -o pipefail
export GREETWELL_BACKUP_KEY=age1...
pg_dump -Fc -h db.example.com -U greetwell greetwell | greetwell encrypt > new.backup || rm new.backup
```

Put the database's password into `~/.pgpass`: others on the computer can see what is in a command.

`greetwell decrypt` reads a line with the private key and then the backup, and writes a file for
`pg_restore`. Use what it writes only if it ends without an error. The files have the format of
[age](https://age-encryption.org), so its own program opens them too.
