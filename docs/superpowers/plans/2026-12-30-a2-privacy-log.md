# A2: Log, export and deletion, implementation plan

**Goal:** a teammate exports or deletes everything about a customer in a minute, administrators can tell who did it, and
old conversations go away by themselves if the company wants that.

**Architecture:** Migration 0012 adds the table `log`, which refuses changes, and the setting. `internal/audit` writes entries
in the transaction of whoever makes a change, and lists them. It knows nothing of `auth`, so that `auth` can use it.
`internal/export` writes the ZIP file while it downloads. `internal/retention` has the setting and the job.

**Spec:** [A2 design](../specs/2026-12-30-a2-privacy-log-design.md)

## Decisions

- An entry has an action, the id of what it is about, a label (never for customers or companies), a number, and changes with
  the value before and after. Entries without a change aren't written.
- The trigger that runs before a contact is deleted also removes their texts in conversations with others. So every way of
  deleting does it.
- The export reads `customer_parts` and `customer_files` only. Private texts come from one separate query, and only if chosen.
- The export reads everything in one snapshot. At most two run at once on a server, because each keeps a connection.
  If one fails halfway, the connection breaks, so that nobody takes half a file for a whole one.
- The job counts what it deletes in the row of the setting, in the same transaction, and writes one entry when it is done.
  So a stop in the middle loses nothing.

## Review focus

- Private text, or another customer's, in a normal export. Names of files in notes.
- An operation that changes access and writes nothing, or writes a password or token.
- Something about a deleted contact that stays anywhere.
- The job deletes a conversation whose customer writes at that moment, or before the 24 hours are over.
- A file name that leaves the folder, or a script in the readable page.

## Tasks

- [x] **1. Log:** migration, `internal/audit`, every operation and command writes, a test that knows all of them.
- [x] **2. Deletion:** texts in conversations with others, what would go, ids in the server's output.
- [x] **3. Export:** permission, ZIP file, tests with hostile content, notes and other customers.
- [x] **4. How long:** setting, preview, job.
- [x] **5. App:** the tabs "Privacy" and "Log", export and delete on a contact, five languages, mock server, browser tests.
- [x] **6. `docs/privacy.md`, decisions, NOTICE.**
