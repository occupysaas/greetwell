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
- The log keeps the contact's id, who deleted it and when. Nothing else stays in the database.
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

**Restoring a backup brings deleted contacts back.** For this, the server writes a line to its own output for each deleted
contact, and for each that was merged into it before, with nothing but the id:

```text
2026/12/30 14:05:00 INFO a contact was deleted contact=0123456789abcdef01234567
```

Keep this output somewhere that isn't part of the backup, for as long as you keep your oldest backup. After restoring:

1. Get the ids from the output since the backup was made:

   ```bash
   grep -oP 'a contact was deleted contact=\K[0-9a-f]{24}' server.log | sort -u > deleted.txt
   ```

2. Create an API token under **Account**, as someone who may delete contacts, and delete them again:

   ```bash
   read -rs TOKEN   # paste the token; this way it isn't kept in the shell's history
   while read -r id; do
     curl -sS -o /dev/null -w "$id %{http_code}\n" -X DELETE \
       -H "Authorization: Bearer $TOKEN" "https://support.example.com/contacts/$id"
   done < deleted.txt
   ```

   `200` means deleted, `404` means that the backup didn't have this contact. Anything else needs another try.

3. Delete the token.

Conversations and texts that were deleted one by one come back too, and the output doesn't list them. The setting for old
conversations does its part by itself.
