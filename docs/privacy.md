# Customers' data: export, deletion and backups

This page is for whoever runs Greetwell. It isn't legal advice: which rules apply to you, and what you must keep, is for
you to find out.

## "Send me everything you have about me"

Open the contact, then **More actions → Export data**. You get a ZIP file with the contact's details, their conversations
and files. `conversations.html` is for reading, the `.json` files are for programs.

- **Private notes** are only in it if you tick the box, in the folder `private/`. Read them before you pass the file on:
  they may name other people. Otherwise `contact.json` says how many were left out.
- **Other customers'** messages are left out, and the file says how many. What your team wrote is in it, and may quote them.
- A download that breaks off gives no usable file. Start it again.

This needs the permission "Export contacts". Only administrators have it at first.

## "Delete me"

Open the contact, then **More actions → Delete**. It shows what goes before you agree. It is at once and for good.

- Conversations that only this contact was in are deleted.
- In conversations with others, the contact's texts and files are removed. What your team wrote stays, even if it quotes them.
- The log keeps the contact's id, the ids of those merged into it, who deleted it and when. Nothing else stays in the database.
- Emails that were sent and files that were downloaded are out of reach.

## Old conversations

Under **Team → Privacy**, an administrator can have closed conversations deleted 30 days to 10 years after their last
message. At first they are kept forever. The first deletion comes 24 hours after a change. Open and snoozed conversations
are never deleted, and contacts stay.

## The log

**Team → Log** shows administrators who exported, deleted or changed access. Entries stay for two years. Nobody can change
them in Greetwell, but someone with full access to the database can. If that matters to you, copy the table `log` to
another place regularly.

## Backups

**What was deleted is still in older backups.** Keep backups only as long as you need, and tell customers how long that is.

**Restoring a backup doesn't bring deleted contacts back,** if you keep `greetwell-deleted.txt` with your backups.
[`backup.sh`](backup.md) writes the ids of deleted contacts into it, and of those that were merged into them before.
`restore.sh` deletes them again before you start Greetwell.

Contacts who were deleted after the last backup aren't in it. For these, the server also writes a line to its own output:

```text
2026/12/30 14:05:00 INFO a contact was deleted contact=0123456789abcdef01234567
```

Docker deletes this output when you upgrade, so keep it elsewhere if this matters to you. After restoring, this deletes the
contacts in it again:

```bash
sed -nE 's/.*a contact was deleted contact=([0-9a-f]{24}).*/\1/p' server.log | docker compose run --rm -T greetwell delete-contacts
```

Ids that the backup doesn't have do no harm.

Conversations and texts that were deleted one by one come back, and no list has them. The setting for old conversations
does its part by itself.
