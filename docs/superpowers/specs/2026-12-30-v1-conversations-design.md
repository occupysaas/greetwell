# V1: Conversations, design

- **Issue:** [#10](https://github.com/occupysaas/greetwell/issues/10)
- **Status:** Written while the maintainer was away, after "keep going". The decisions are for the maintainer to confirm in the pull request.
- **Source:** Intercom's OpenAPI description 2.14, at the commit in `api/operations.json`.

## Goal

The 12 operations about conversations work: start, reply, note, close, snooze, open, assign, participants, redact, delete, search. Private notes can't reach a customer by any path that exists or comes later. There are no pages yet: the inbox is V3.

## Decisions

### Private notes

1. **Whether a customer may see a part is decided when it is written,** in a column `public`. Only these are: comments, quick replies, and the text of a close.
2. **Everything for customers reads the view `customer_parts`,** never the table. It has only public parts, only of kinds on a list, and no teammate's email address. W3 (widget), E1 (email) and P2 (webhooks) use it.
3. The database refuses a note that is public.
4. The text of an assignment is private. The description calls it a "response in the conversation" and doesn't say who sees it. Not showing it is the safer mistake.

### Formatting

5. **Messages are kept as cleaned HTML.** On the way in, the HTML is parsed, and written again with only `p br b i u s code pre blockquote ul ol li h1 h2 h3 hr a`. Links go to `http`, `https`, `mailto` or `tel`. There are no other attributes. A picture becomes a link, because loading it would tell its sender who reads.
6. Text without tags keeps its lines. `display_as=plaintext` answers with text.

### Files

7. **Files are kept in PostgreSQL,** so that a backup has everything and several servers need no shared disk. At most 10 for each message, 10 MB each and 25 MB together.
8. A file's address needs a session or API token, like everything else. Only pictures open in the browser. Everything else is downloaded.
9. `attachment_urls` are fetched by the server: only pictures, only from public addresses. Otherwise anyone with a token could look around in the private network.

### States

| What happens | State | Waiting since | Read |
|---|---|---|---|
| A contact writes | open | now, unless already waiting | no |
| A teammate comments | stays | nobody waits | yes |
| A note | stays | stays | stays |
| Close | closed | nobody waits | stays |
| Snooze until a time | snoozed, then open | stays | stays |
| Assign to someone | open | stays | stays |

10. Opening, or closing with a text, also assigns a conversation that has no assignee, as the description allows. Doing what is already so adds nothing.
11. A blocked contact can't write: 403.
12. `POST /messages` with `in_app` makes the conversation at once. Unless `create_conversation_without_contact_reply` is true it starts closed, so that it isn't in anyone's way until the contact answers. `email` gets 400 until E1.

### People

13. A contact writes only in conversations that they are in. `last` means their newest one.
14. `admin_id` other than your own needs an administrator, as for notes on contacts.
15. When a contact is deleted, so are the conversations that only they are in. In others their messages stay, without a name. Merging a lead moves its conversations.
16. Everyone who is signed in sees and edits. Only administrators delete. A1 decides more.
17. Deleting and redacting are for good. The description keeps the data for 7 days, which we would have to explain to whoever asked for the deletion.

### Lists and search

18. Lists have the newest conversation first, in the order in which they were made. By the last change, a page could miss some.
19. Search has the fields that we fill. Tags (C2), teams (V2) and statistics (R1) get 400 until then. Intercom's words for `source.body` are kept: `=` finds a whole word.

## Out of scope

Rules, teams, the inbox, email, the widget, uploads from the web app (V3), translations, AI fields.

## Tests

- For each operation: the answer has the form of the contract, someone signed out gets 401.
- Notes: written in every way there is, and never in `customer_parts`.
- Cleaning: known attacks, and what it cleans stays the same when cleaned again.
- Fetching pictures: private addresses, redirects to them, endless answers, other kinds of files.
- Several replies at once all arrive. Snoozed conversations open once, also with several servers.
