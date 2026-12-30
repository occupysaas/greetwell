# V3: Shared inbox, design

- **Issue:** [#12](https://github.com/occupysaas/greetwell/issues/12)
- **Status:** Written after the maintainer said to start V3. The decisions are for the maintainer to confirm in the pull request.
- **Source:** Our own pages and our own API. Nothing here copies Intercom's interface.

## Goal

A team reads and answers conversations in one place, sees at once what is new, and doesn't answer twice.

## Decisions

1. **Default views:** Mine, My teams, Unassigned, All. Each team that someone is in also has a view. The inbox opens with Mine.
2. Each view has three tabs: open, snoozed, closed. Views show how many are open.
3. **Default order: the newest message first.** The other order is who has waited longest. Closing, assigning or reading a conversation doesn't move it: only messages and notes do.
4. **Saved views belong to one person,** at most 20. A view is a choice of state, person, team and order. Searching for words comes with V5.
5. A conversation opens in the large dialog over the list, as `docs/agents.md` asks. Its address can be shared. The contact's profile is a second tab in it.
6. **Answering twice:** the dialog shows who else reads or writes. If a colleague answers while someone writes, a warning stands above the form until they send or clear it. It doesn't stop them.
7. A conversation counts as read, for everyone, once someone who may answer opens it.
8. The reply form has two kinds, Reply and Note. A note has another color and says who can see it. It starts with Reply, and goes back to it after sending.
9. Keys: `j` and `k` move, `Enter` opens, `r` replies, `n` writes a note, `a` assigns, `s` snoozes, `e` closes or opens, `?` lists them. `Ctrl+Enter` sends. **Keys of one letter can be turned off,** which WCAG 2.1.4 asks for.
10. Messages are shown from the few tags that the server lets through, built again in the browser from the same list. No HTML is put into the page as it is.
11. The home page stays, and links to the inbox.

## Our API

- `GET /api/greetwell/1/inbox`: conversations for a list, 50 at a time, with `state`, `assignee`, `team`, `sort` and `cursor`.
- `GET /api/greetwell/1/inbox/{id}`: one of them.
- `GET /api/greetwell/1/inbox-views`: how many are open in each view, and the saved views.
- `POST`, `PUT` and `DELETE` on `/api/greetwell/1/inbox-views`: saved views.

Reading and answering uses the compatible API.

## Out of scope

Search (V5), saved replies (V4), tags (C2), doing something to many at once, starting a conversation, a phone app.

## Tests

- Lists, counts and one conversation show only what someone's role allows. Saved views are only for their owner.
- Paging with both orders neither skips nor repeats.
- In the browser: two people in one conversation, only the keyboard, a note that never looks like a reply, a message that tries to run a script.
