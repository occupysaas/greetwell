# A2: Log, export and deletion, design

- **Issue:** [#9](https://github.com/occupysaas/greetwell/issues/9)
- **Status:** Approved by the maintainer on 2026-12-30, with the three proposals below.
- **Source:** Our own pages and our own API. The page of the log follows SereneHR's `internal/audit` at `eafd08c`. NOTICE
  records what is copied. `DELETE /contacts/{contact_id}` is compatible and keeps its answer.

## Goal

A customer writes "send me everything you have about me" or "delete me". A teammate does it in a minute, without help from
someone who knows the database. Afterwards an administrator can tell who did it and when. Old conversations go away by
themselves, if the company wants that.

This isn't legal advice. Which rules apply, and what must be kept, is for each company to find out.

## Decided by the maintainer

1. **How long are conversations kept at first?** (The brief's question.) Proposed: forever, until an administrator chooses a
   time. An update that deletes conversations because nobody changed a setting can't be undone. The cost: whoever never
   looks at the setting keeps everything.
2. **Are private notes in the export?** Proposed: not unless the teammate ticks a box, and then in a folder of their own. The
   export always says how many notes it leaves out. Notes may name other people or be meant only for the team, and the file
   often goes straight to the customer. The cost: someone has to decide each time, and the law may give a customer a
   right to some of them.
3. **What happens to a deleted contact's messages in conversations with others?** Proposed: their text and files are removed,
   and "This text was removed" stays in their place. Today (decision 25) the text stays, without the name. But what
   someone wrote often says who they are. The cost: the others lose part of the conversation. Conversations that only the
   contact was in are deleted completely, as today.

## Approaches

**Writing the log**

- **In the code that makes the change, in the same transaction (proposed).** Both are saved or neither, and it can say what
  was meant, such as "deleted Rosa's data" instead of 40 deleted rows. A test goes through all operations and fails if one
  that deletes or changes access writes nothing.
- Triggers in the database, as in SereneHR. They miss nothing, but they don't see exports, and one deletion becomes many entries.

**The export**

- **Made while it downloads (proposed).** Nothing is stored, so no copy with a customer's data is left behind.
- Made in the background, with a link by email. That suits very large exports, but the copy has to be protected and deleted.

## The log

1. It records:
   - **Data:** a contact was exported, deleted or merged into another. A conversation or company was deleted. A text was redacted.
   - **Access:** a person was added or changed (role, administrator, active, email address, password), also from the
     command line. A role, or who is in a team, was changed. An API token was made or deleted.
   - **Settings:** the time to keep conversations was changed. Old conversations were deleted, one entry a day with their number.
2. Each entry has the time, the person, the API token if one was used, what happened, and to whom or what. For a change of
   access it has the old and the new value. Passwords and tokens are never in it.
3. **Nothing about a deleted contact stays in the log except the id.** While a contact exists, the page shows the name.
4. Only administrators see the log. It can be narrowed down by person, kind and days, 50 at a time.
5. Nobody can change it or delete from it in the app or the API. Entries are deleted after two years.

## Export

6. "Export data" in the menu of a contact downloads a ZIP file with:
   - `contact.json`: all fields, companies, and contacts that were merged into this one.
   - `conversations.json`: all conversations the contact is in, with the messages that customers can see.
   - `conversations.html`: the same to read, without scripts and without loading anything from elsewhere.
   - `files/`: the attached files, under names that are safe on every system.
   - `private/`: notes on the contact and in conversations, only if chosen.
7. In conversations with other customers, the others' messages and names are left out. It says so there.
8. It needs a new permission, "Export contacts", and a role that sees all conversations. Otherwise the export would be
   incomplete without saying so, or show what the teammate may not see. No role has the permission at first. Administrators do.
9. The entry in the log is written before the download starts. If it then breaks off, the entry stays.

## Deletion

10. "Delete" shows first what goes: how many conversations, and in how many with others the texts are removed. The permission
    is "Delete contacts", as today.
11. It is at once and for good. There is no bin. Merged contacts, notes, files, words of the search, mentions and notifications go too.
12. What teammates wrote in conversations with others stays, even if it quotes the contact. The dialog says so.

## How long conversations are kept

13. A new tab "Privacy" on the page "Team", for administrators: keep forever, or delete after 30 days to 10 years.
14. It counts from the last message, and only for closed conversations. Open and snoozed ones are never deleted.
15. Before saving, the form shows how many conversations would go now. The first deletion comes 24 hours after the setting
    was changed, so there is time to undo a mistake.
16. A job deletes in small steps, so that the inbox stays fast. Contacts stay, also without conversations.

## Backups

A new page, `docs/privacy.md`, explains:

- What was deleted is still in older backups. Keep those only as long as you need, and tell customers how long that is.
- Whoever restores a backup brings deleted contacts back. So the server also writes the id of each deleted contact to its own
  output, which isn't part of the backup. After restoring, delete these ids again. It gives the commands.
- The setting for old conversations does its part by itself after restoring.

How to make a backup comes with L1.

## Interfaces

- `GET /api/greetwell/1/log`: the entries, with filters and a cursor.
- `GET /api/greetwell/1/contacts/{id}/export`, with `notes=true` for the private ones. `GET …/contacts/{id}/deletion`: what would go.
- `GET` and `PUT /api/greetwell/1/retention`, and `GET …/retention/preview?days=`.

## Storage

A new migration, with the next free number when it merges: the table `log`, which refuses changes, and the setting for how long.
`internal/audit` writes and shows the log, `internal/retention` has the setting and the job.

## Out of scope

- Intercom's `GET /admins/activity_logs`. P3 can build it on this log. Its export operations are about reports and content.
- Signing in and out, and who looked at what, in the log.
- Exporting everything at once, and a page where customers do this themselves.
- Deleting contacts by age, and deleting teammates' accounts. Those are deactivated, because their name belongs to what they wrote.
- Different times for each team. R1 decides how reports deal with deleted conversations.

## Tests

- **Access:** each operation with someone who isn't allowed. No export without seeing all conversations.
- **Private notes:** no file of a normal export has a word of a note or of an assignment's text, nor the name of a file in one.
- **Other customers:** nothing of theirs is in an export. After a deletion, a search of all tables finds nothing of the contact
  but the id.
- **The log:** every operation that deletes or changes access writes an entry. If the change fails, there is none.
- **Hostile content:** file names such as `../../x`, scripts in messages, and contacts with very many or large files.
- **How long:** just before and after the limit, open ones, a customer who writes while the job runs, two servers at once.
- **In the browser:** all three, keyboard only, desktop and phone, light and dark, Hebrew.

## Known limits

- Emails that were already sent, and files that were downloaded, are out of reach.
- An administrator of the database can change the log. Only a copy somewhere else would prevent that.
- A conversation that is open and forgotten stays forever.
