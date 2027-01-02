# Customers' data: export, deletion and backups

This page is for whoever runs Greetwell. It isn't legal advice: which rules apply to you, and what you must keep, is for
you to find out.

## The website widget

Opening the widget creates no contact. The widget uses no cookies. Anyone using the same browser
profile on the same site can reopen a visitor's past chats. On a shared computer, go back to the list of
chats, choose **Forget this device** and confirm. This clears the browser's secret and asks the server
to revoke it. The team keeps the conversations.

When a visitor first writes, the widget saves a random secret in your site's `localStorage`. Each origin has its own
storage. Scripts on that origin can read the secret. If storage is unavailable, the widget keeps it only on that page.
The server keeps only a hash. The secret works for 90 days after the last recorded use, updated at most once an hour.
The browser can forget sooner. Expiry leaves the conversations in the inbox and can leave the old secret in the
browser until the widget checks it again.

For visitors and signed-in users, the tab's `sessionStorage` keeps only the open chat's ID and the fact
that it was open. This reopens the chat on another page of the same origin. The ID alone grants no access.
Unsent drafts disappear on navigation. Shutdown clears the saved chat.

While the tab is visible, an open widget with an identity listens for changes. A closed widget checks
for unread answers once a minute for visitors with a secret and signed-in users with chats.
Neither check extends the 90 days. Opening and using the widget does. The server records which
answers each contact has seen and when. Typing signals contain no draft text.

An address a visitor types can receive [answers and ticket notices by email](email.md#website-chats). It proves no ownership
and opens no history. Someone who later emails the team separately may have two contacts.

For [signed-in users](widget-identity.md), the widget keeps the token only in memory. When the visitor's conversations
move to a user, the visitor secret stops working. Call `Greetwell('shutdown')` at sign-out to clear the widget and
ask the server to forget any visitor secret.

### Networks and counts

A network means one IPv4 address or the first 64 bits of an IPv6 address. When someone writes
without signing in, Greetwell keeps the time and a keyed hash of the network with the contact.
Each message replaces this record or clears it if a proxy hides the network. After 24 hours it
stops counting and the next cleanup removes it. Deleting the contact or merging the visitor into
a user clears it too. A separate network block can last for 24 hours from the block, even after
deletion or a merge.

The server makes a random key. The hash alone hides the network, but someone with the whole
database has the key and can work out the network by trying possible addresses. Neither the
address nor the hash appears in the widget's warnings, the app, API responses, webhooks or exports.

The widget uses the same hash to [count requests](widget-identity.md#widget-limits) by network.
It also counts by contact or signed-in user ID. Counters for new visitors, messages and file sizes
are in the database for 15 minutes or 24 hours, with expired rows removed at cleanup. Read counts
last up to 15 minutes in each server's memory and disappear on restart. Each widget chat records
whether its visitor was signed in when it began so signing in later doesn't change flood counts.

## Ticket fields

The title, description and other [ticket fields](tickets.md) are private to teammates
who can see the conversation. The history keeps the old and new values. Removing the
text of a change clears both values from that line. Edit the field separately to clear
its current value and check other lines for copies.

## "Send me everything you have about me"

Open the contact, then **More actions → Export data**. You get a ZIP file with the contact's details, their conversations
and files. `conversations.html` is for reading, the `.json` files are for programs.

- **Private notes** are only in it if you tick the box, in the folder `private/`. Read them before you pass the file on:
  they may name other people. Otherwise `contact.json` says how many were left out.
- **Customer tickets** include the type and state. To include fields, their history and internal
  tickets, tick the box for private notes. Check `private/tickets.json` and the notes before sharing
  anything. Without the box, the file gives no sign of the omitted fields or internal tickets.
- **Other customers'** messages are left out, and the file says how many. What your team wrote is in it, and may quote them.
- The export lists when each visitor session was last used. It leaves out secrets and their hashes.
- A download that breaks off gives no usable file. Start it again.

This needs the permission "Export contacts". Only administrators have it at first.

## "Delete me"

Open the contact, then **More actions → Delete**. It shows what goes before you agree. It is at once and for good.

- Conversations and Customer tickets that only this contact was in are deleted.
- Trackers stay without the contact. Back-office tickets about them are deleted unless linked
  to a conversation with another contact. Check the tickets that stay for names and other
  personal details in fields, history, notes and files.
- In conversations with others, the contact's texts and files are removed. What your team wrote stays, even if it quotes them.
- The log keeps the contact's id, the ids of those merged into it, who deleted it and when.
- Emails that were sent and files that were downloaded are out of reach.

Deleting a contact ends their visitor sessions. It doesn't delete their account on your site. Delete that account
there too if they asked you to. If your site still signs tokens for them, writing again creates a new, empty contact.

## Old conversations

Under **Team → Privacy**, an administrator can have closed conversations deleted 30 days to 10 years after their last
message. For tickets, count from the last message or the last ticket change, whichever came later.
Changing a field, state, company, link or assignment counts. Reading the ticket doesn't. Deleting a company or a linked
conversation doesn't restart the clock, even though the ticket loses that company or link.
By default Greetwell keeps closed conversations forever. The first deletion comes 24 hours after you change
the setting. Open and snoozed conversations are never deleted, and contacts stay.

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
