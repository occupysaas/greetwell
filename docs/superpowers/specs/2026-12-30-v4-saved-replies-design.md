# V4: Saved replies and mentions, design

- **Issue:** [#13](https://github.com/occupysaas/greetwell/issues/13)
- **Status:** Approved by the maintainer on 2026-12-30, with the three proposals below.
- **Source:** Our own pages and our own API. Version 2.14 of Intercom's description, which we follow, has
  neither saved replies nor mentions. Version 2.19 lets programs read saved replies ("macros"). We use its
  way to write fields, so that P3 and an import can build on this.

## Goal

A teammate answers a common question in a few seconds, with the customer's name in the right place and
without sending "Hi ," by mistake. In a note, they can ask a colleague for help, and the colleague finds it.

## Decided by the maintainer

1. **Who may edit shared replies?** Proposed: administrators, and roles with a new permission, "Change shared
   replies". No role has it at first. Everyone who answers customers can use shared replies and keep private ones.
   A mistake in a shared reply goes to many customers under other people's names, so it is worth a switch.
2. **Where does a mention show up?** Proposed: a "Mentions" view in the inbox. Notifications come with N1, and
   until then a mention without the view would reach nobody.
3. **What if the colleague can't see the conversation?** Proposed: they can't be mentioned in it. A mention never
   gives anyone access.

## Approaches

**Filling in the fields**

- **On the server, when a reply is chosen (proposed).** One place knows the fields and checks who may see them.
  The teammate reads the finished text before it goes out.
- In the browser. Less work, but the page would need all the contact's data, and access would be checked in two places.
- On the server, when it is sent. Nobody would see the mistake before the customer does.

**Saving a mention**

- **With an operation of our own that takes the note and the ids of the people (proposed).** Both are saved
  together or not at all, and two people with one name aren't confused.
- Finding `@Name` in the text of any note. Names change, repeat and have spaces.
- An extra field in the compatible reply operation. It would no longer match Intercom's description.

## Saved replies

1. A saved reply has a name (up to 100 characters) and a plain text (up to 10,000), as the reply form has. No files.
2. It is **private** or **shared**. A private one exists only for its owner: for others, administrators included,
   it is 404. A shared one belongs to the team and stays when its author leaves.
3. The owner can share a private one if they may change shared replies. A shared one can't become private: that
   would take it from everyone else.
4. Names are unique among shared ones, and among each person's private ones, whatever the case.
5. At most 1,000 shared ones, and 200 private ones for each person.
6. Using them needs the permission to write in conversations. So does the new permission.

### Fields

| Field | Filled in with | Without permission to see contacts |
|---|---|---|
| `{{user.name}}` | The contact's name | the same: the inbox shows it already |
| `{{user.first_name}}` | The first word of that name | the same |
| `{{user.email}}` | The contact's address | the same |
| `{{user.phone}}` | The contact's phone number | counts as empty |
| `{{company.name}}` | Their company, if they have exactly one | counts as empty |
| `{{teammate.name}}`, `{{teammate.first_name}}` | Whoever is writing | the same |

7. `{{user.first_name|fallback:"there"}}` says what to write if the value is empty. The form inserts fields from a
   menu and asks for this text, so nobody has to learn the syntax.
8. A field that we don't know is refused when saving, by name. Custom attributes come with C2.
9. If a value is empty and has no fallback, the field stays in the text, a message names it, and sending is refused
   until it is replaced or removed. Other text with `{{ }}`, such as a code sample, can be sent.
10. In a conversation with several contacts, the one who wrote last counts, or else the first.
11. Values are filled in once. A contact whose name is `{{user.email}}` gets exactly that name. Values are plain
    text and are escaped like anything that a teammate types.

The first word isn't the given name in every language. The full name is the first choice in the menu for that reason.

### In the app

12. A new page, "Saved replies", for those who write in conversations. Two tabs: Shared and Mine. It has a search,
    a pager, and a small dialog to add or change one. Without the permission, shared ones open to read only.
13. The reply form has a "Saved reply" button, and the key `q` does the same. A small dialog searches names and
    texts and shows the chosen one filled in for this customer. "Insert" puts it where the cursor is. **Nothing is
    ever sent by choosing one.** It works for replies and notes.

## Mentions

14. Typing `@` at the start of a word in a **note** suggests colleagues. Arrow keys and Enter choose, Escape closes.
    A "Mention" button does the same, for phones and for those who don't know the sign. In a reply, `@` is only text.
15. Only active colleagues who can see this conversation are suggested. The server checks it again when saving, and
    refuses the whole note otherwise.
16. Whoever was chosen, and whose `@Name` still stands in the text, is mentioned: at most 20 in a note. The name is
    shown in bold, as it was written, also if the person changes their name later.
17. The "Mentions" view lists conversations where someone was mentioned, with the tabs open, snoozed and closed. Its
    number is how many of them they haven't opened since, and each tab has its own. Opening a conversation clears it for that person only.
18. Someone who can no longer see a conversation no longer finds it in this view, nor in its number.
19. Redacting a note removes its mentions. Deleting a conversation removes them too.
20. Mentions are kept apart from the note and aren't in `customer_parts`. Programs that use the compatible API see
    the note as before, with `@Name` in its text.

## Our API

All under `/api/greetwell/1`.

| Operation | What it does |
|---|---|
| `GET /saved-replies` | Those that one may use, by name, 50 at a time, with `kind`, `query` and `cursor` |
| `POST /saved-replies`, `PUT` and `DELETE /saved-replies/{id}` | Add, change, delete |
| `GET /inbox/{id}/saved-replies/{reply}` | The text filled in for this conversation, and which fields are empty |
| `GET /inbox/{id}/colleagues` | Who can be mentioned here, with the address that tells two of one name apart |
| `POST /inbox/{id}/notes` | A note with files and mentions |
| `PUT /inbox/{id}/mentions-seen` | Clears one's own mentions here |

`GET /inbox` gets `mentioned=true`, `GET /inbox/{id}` the mentions in its notes, and `GET /inbox-views` the number.

## Storage

A new migration, with the next free number when it merges.

- `saved_replies`: name, text, owner (empty if shared), and when it was made and changed.
- `mentions`: the note, its conversation, the person, the name as written, and when it was seen.
- Existing roles don't change.

## Out of scope

- Automatic actions, such as closing after a reply (the brief leaves them out).
- Replies for some teams only, files or formatting in replies, folders, how often one is used.
- Mentioning a whole team. Notifications (N1).
- Saved replies in the compatible API (P3).

## Tests

- **Access:** someone else's private reply can't be read, filled in, changed or deleted, not even by an
  administrator. A member without the permission can't add, change, share or delete shared ones.
- **Filling in:** only for a conversation that one sees. Phone number and company stay hidden without permission.
  Empty values, fallbacks, several contacts, a name that looks like a field, a name with HTML in it.
- **Mentions:** a colleague who can't see the conversation is refused, for each kind of role, and so is someone
  deactivated. Nothing of the note is saved then. Losing access removes it from the view and the number.
- **Privacy:** neither the note nor a mention is in anything for customers.
- **In the browser:** insert a reply and mention someone with only the keyboard, on desktop and phone, in light and
  dark, and in Hebrew. An empty field stops sending.

## Known limits

- If two people change a shared reply at the same moment, the last one wins.
- C2 (attributes) is claimed by someone else and will add fields to the same list. Whichever merges second adapts.
