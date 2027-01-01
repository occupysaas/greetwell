# W3: Live chat in the widget, implementation plan

> **For agents:** build this task by task with superpowers:subagent-driven-development or superpowers:executing-plans.

**Goal:** a visitor writes in the widget and gets the answer there or by email, and never sees a private note or someone else's conversation.

**Architecture:** the database decides what a visitor may see: two views, one function that says where an answer goes, and signals of its own. `internal/conversations` gets the visitor's operations, because they change conversations through `talk` like everything else. `internal/live` gets streams for visitors. In the widget, `chat.ts` has the state without the page, and `view.ts` shows it.

**Tech stack:** Go, PostgreSQL 18, TypeScript without packages in the widget, Vue in the app. Nothing new.

**Spec:** [W3 design](../specs/2026-12-31-w3-widget-conversations-design.md)

## Rules for every task

- Visitors' queries read only `visitor_parts` and `visitor_files`, with `widgetauth.Conversations`. Never `conversations.title`, `active_at`, `updated_at` or the state `snoozed`: they tell what teammates do.
- What isn't the visitor's answers 404, like what doesn't exist.
- In 15 minutes: **60** messages for each visitor and **300** for each network, of which **5** and **20** with files. **10** address changes. **300** times each for typing and seen.
- Text has at most **10,000** characters. Files: **10**, **10 MB** each, **25 MB** together.
- Streams: **5** for each contact and **200** for each network, on each server. Checked every **25** seconds.
- `/widget/unread` and `/widget/live` never renew the 90 days.
- Ids of conversations, messages and files are strings in JSON, in `sessionStorage` and in TypeScript. `sentId` is the widget's own, 128 random bits, made by `createChat` once for each message and kept for every retry.
- Locks: conversations in the order of their ids, then contacts.
- No text of a message, address, secret or token in the server's output.
- `loader.js` stays within 3 KiB and `widget.js` within 25 KiB, gzipped.
- All texts in en, de, fr, he and pt-BR. Commits with `git commit -s`. The migration takes the next free number when it merges, now `0020`.
- Each new operation goes into `api/own.json` and what is generated from it, and into the lists of `access_test.go` and `privacy_test.go`, which then call it.
- No required test measures time. Tests set the clock or send the signal.

## Decisions

- **Parts are compared by id** for what was seen. The row lock of a conversation gives its parts their order, and dates can be made up through the API.
- **Typing isn't stored.** It is a signal that runs out by itself in the browser: after 8 seconds in the inbox, and 30 in the widget, because presence is renewed every 20.
- **The inbox answers through its own operation,** as it does for notes. The compatible one stays as it is and never asks.
- **An address that a teammate set isn't shown to the visitor.** The widget then just doesn't ask for one.
- **Sending an unchanged address in `PUT /contacts/{id}` leaves it typed.** Forms send every field, so this alone is no decision of a teammate.
- **In a chat from the widget, an answer goes only to whoever wrote last before it,** by the ids of the parts, and to nobody if that contact has no address, was removed or is gone. Today's fallback to another contact stays for all other conversations.
- **Two merged contacts with the same `sentId`:** the user's stays. Random ids don't meet by accident, so this only happens to someone who does it on purpose, and to nobody else.
- **"Chat closed" comes from the chat's state,** not from a message: closing without a text writes a part that customers don't see.
- **Merging by a teammate keeps the mark** if the address moves to the user. A token's email removes it.

## Review focus

Each has a test in the task named.

- A site has shortcuts such as `/` or `s`: typing in the widget never sets them off (7).
- Enter while choosing a Japanese or Chinese word doesn't send the message (7).
- A laptop sleeps with the widget open: after waking, missed answers are there, although the connection never reported an error (6).
- Someone signs in while their message is on its way: it is there once, under the user (2).
- The same chat is open in two tabs: a message sent in one shows in the other, and reading it in one removes the dot in both (6).

## Tasks

### Task 1: What is email, what was seen, and whose address it is

**Files:** create `internal/store/migrations/0020_widget_chat.sql`, `internal/server/widget_email_test.go`. Change `internal/contacts/contact.go`, its search, `internal/conversations/{conversations,email,write}.go`, `internal/mailbox/{ingest,sender}.go`, `internal/server/server.go`, `internal/export/export.go`.

**Produces:**
- Columns: `contacts.email_typed boolean NOT NULL DEFAULT false`, `conversation_parts.by_email boolean NOT NULL DEFAULT false` (`keep_private` also refuses changing it, and `customer_parts` gets it as its last column), `conversation_contacts.seen_part bigint` and `seen_at timestamptz`, `email_outbox.contact_id text REFERENCES contacts ON DELETE SET NULL`, `presence.to_customer boolean NOT NULL DEFAULT false`.
- Table `widget_messages (contact_id → contacts ON DELETE CASCADE, sent_id text, part_id → conversation_parts ON DELETE CASCADE, PRIMARY KEY (contact_id, sent_id))`.
- SQL function `goes_by_email(conversation bigint) RETURNS boolean`: whether the contact's public part with the highest id is `by_email`. False without one.
- SQL function `answered_contact(part bigint) RETURNS text`: the contact of the newest part by a contact before this one, if still in the conversation.
- View `visitor_parts`: the rows of `customer_parts` with `by_email`. Where it is true, `body`, `body_text`, `options` and `choice` are NULL. View `visitor_files`: the rows of `customer_files` whose part is neither `by_email` nor redacted.
- Triggers that notify `visitor:<contact id>` for each contact in the conversation: only if it is `from_widget`. They are on `conversation_parts` if the row is public, on `conversation_contacts` for that contact, on `conversations` when it becomes closed or stops being it, and before one is deleted, because its rows can't say any more where they belonged. The `live` trigger on `conversation_contacts` no longer fires when only `seen_part` or `seen_at` changes.
- `forget_contact_email` moves waiting emails by `email_outbox.contact_id` where it is set, and by address only where it isn't. The sender checks that this contact is still in the conversation and still has this address.
- `contacts.TypeAddress(ctx, tx, contact, email string) error`: sets a lead's address with the mark, and clears `has_hard_bounced`. 409 `address_set` if it has one without the mark.
- `mailbox.SawAnswers(ctx, tx, conversation int64, contact string, part int64) error` and `mailbox.AddressTyped(ctx, tx, contact string) error`, set as `conversations.Service.OnSeen` and `OnAddress` when email is on.

- [x] `TestEmailSideOfAChat`: in a `from_widget` conversation, an email reply (through `Ingest`) is `by_email`, and so is the teammate's next answer, which is queued as `reply` without delay. After a part that the contact writes through the API, the next answer isn't `by_email` and is queued as `handoff`. `visitor_parts` has no text of the first two, `visitor_files` not their files. Changing `by_email` fails. Choosing an option of the email side through the compatible API gives 400 and copies nothing.
- [x] `TestChatRecipient`: two contacts in a chat, the last writer without an address: nobody gets an email, and after typing one only they do. Both with the same address: merging or changing one leaves the other's waiting email alone. Removed from the chat before sending: no email.
- [x] `Ingest` finds the conversation first, locks it, then the contact, and checks again that they belong together. `TestEmailLocks`: a merge, an email and a typed address for one contact at once, 20 times with `-race`, all end.
- [x] `TestTypedAddress`: lead V types `stranger@example.com`. A new email from there makes a contact of its own, and one that answers an email from V's chat goes to that chat. Changing V's address changes no recipient outside V's chats. `POST /conversations/{id}/customers`, `/reply` to `last` and `POST /contacts/search` by that address don't find V. By id they do, and the web app's list still shows V. After a teammate sets another address, all of them find V, and `TypeAddress` gives 409.
- [x] `TestSeenAnswersArentEmailed`: three answers wait. `SawAnswers` up to the second cancels two. A customer's message, by API or email, cancels none in a `from_widget` conversation, and all in any other, as today. With two contacts, the other one's seeing cancels nothing.
- [x] `TestLateAddress`: two answers without an address, one of them seen. `AddressTyped` queues only the other, and a second call nothing. A waiting email moves to a changed address.
- [x] `TestMergeKeepsSeen`: merging keeps the higher `seen_part`, moves `widget_messages` (the user's stays if both have the same `sent_id`) and `email_outbox.contact_id`.
- [x] `TestVisitorSignals`, listening to the database: a public part, its redaction and its deletion notify each contact. Closing without a text, opening again and deleting the conversation do too. A note, redacting and deleting it, an assignment, snoozing, a tag and a title notify `visitor:` nothing, and neither does anything in a conversation that didn't begin in the widget.
- [x] The export has `seenAt` for each conversation. The tests in `internal/mailbox` pass unchanged.
- [x] Build it, run the tests, commit.

### Task 2: The visitor's chats

**Files:** create `internal/conversations/visitor.go` (reading), `visitor_write.go`, `internal/server/widget_chat_test.go`. Change `internal/widgetauth/visitor.go`, `internal/widget/widget.go`, `internal/auth/limits.go`, `internal/server/server.go`, `api/own.json`.

**Uses:** everything from task 1.

**Produces:**
- `(s *widgetauth.Service) Peek(h)`: like `Require`, without renewing the last use. `(s *widgetauth.Service) Check(r *http.Request) (Visitor, error)`: the same for a request that is already running, without counting wrong ones. `widgetauth.ErrUnknown`.
- `(s *auth.Service) LimitFor(w, r, kind, who string, most int) error` and `Network(r) string`.
- `(s *conversations.Service) VisitorRoutes(mux, *widgetauth.Service)`.
- `WidgetChat {id, preview, at, unread, closed}`, where `preview` is the start of the last visible message and `at` its time.
- `WidgetMessage {id, sentId?, from: me|team|other, name?, at, kind: text|email|removed, html?, text?, files: [{id, name, type, size, width?, height?}], options?: [{id, text}], choice?}`. `name` is only the teammate's. `sentId` is only in the visitor's own.

| Operation | Body | Answer |
|---|---|---|
| `GET /widget/unread` | | `{chats: boolean, unread: boolean}` |
| `GET /widget/chats?before=` | | `{chats, more}`, 20 |
| `POST /widget/chats` | `{sentId, text?, files?: [{name, type, data}]}` | 201 `{chat, message}` |
| `GET /widget/chats/{id}` | | `{chat, messages, older, newer, firstUnread?}`: 50, beginning 10 before the first unread answer, or the newest. With `?before=` or `?after=` the next 50, with `?from=` up to 200 beginning with that one |
| `POST /widget/chats/{id}/messages` | the same and `choice?` | 201 `{chat, message}` |
| `POST /widget/chats/{id}/seen` | `{message}` | 204 |
| `GET /widget/files/{id}` | | the file |

- [x] `TestWidgetChatAccess`, a table of every operation above with each of: no identity, a made-up secret, one of 91 days, one of a merged lead, a teammate's session, an API token (all 401), a blocked contact (403), and another visitor and another user. These get 404 for an id, the same as for one that doesn't exist, and only their own in lists and in `unread`. Tasks 3 and 4 add their operations to this table.
- [x] `TestWidgetChat`: the first message creates a `from_widget` conversation in state `open`, with its response clock and the notification of a new one. A teammate's answer shows with their name. Closing with and without a text shows `closed`, and writing then reopens it with one part of the kind `open`, which shows as the message. A redacted one is `removed` without its text. HTML in the text shows as text. Someone signed in without a contact gets empty lists, and 409 `no_contact` for writing.
- [x] `TestWidgetPages`: with 120 unread answers, the first page begins 10 before the first of them, `after` reaches the newest without a gap, and nothing is seen by loading it.
- [x] `TestWidgetHidesNotes`: a note with a file, redacting it, deleting it, an assignment, snoozing and a new title change no byte of any answer above, and the note's file is 404. Two chats keep their order.
- [x] `TestWidgetHidesEmail`: both sides of an email exchange have `kind: "email"` and nothing else of it, `unread` stays false, and the file is 404. A conversation that began by email isn't in the list.
- [x] `TestWidgetSendsOnce`: the same `sentId` twice, and 8 times at once, makes one message and the same answer, for a first message too. Another visitor can use the same id. In another chat of the same visitor it gives 409 `id_used`. It has 16 to 64 of `A-Za-z0-9_-`.
- [x] `TestWidgetSendsDuringSignIn`: the merge commits while the message waits for the lock. It answers 401 `visitor_unknown`, and sending it again with the token makes one message of the user. If the merge comes after the message, sending it again makes no second one.
- [x] `TestWidgetChoice`: only an option of the newest offer that is visible. An older one, one on the email side, and one of another chat give 400.
- [x] `TestWidgetSeen`: marks up to that message and never goes back. A message of another chat is 404. `unread` changes, and the waiting email is cancelled.
- [x] `TestWidgetFiles`: a PNG is `inline` with its type. HTML, SVG and a PDF are `attachment` with `application/octet-stream`. All have `nosniff`, the sandbox policy and `no-store`. Too many, too large and empty ones give 400. A name with control characters is cleaned.
- [x] Limits: the 61st message gets 429 with `Retry-After`, which `Access-Control-Expose-Headers` names. So does the 6th with files. Others can still write.
- [x] `/widget/unread` with a secret last used 89 days ago leaves the last use as it is. `GET /widget/visitor` renews it.
- [x] Requests before the request and other origins behave as in `TestVisitorOrigins`, for each path. Only these paths are left out of the protection against other sites: a `POST` from another site to `/conversations` is still refused.
- [x] Build it, run the tests, commit.

### Task 3: Away, and the address

**Files:** create `internal/conversations/visitor_away.go`, `internal/server/widget_away_test.go`. Change `internal/sla/office.go`, `internal/conversations/visitor.go`, `internal/server/server.go`, `api/own.json`.

**Produces:**
- `sla.Opens(ctx, db, team *int64, now time.Time) (*time.Time, error)`: when office time goes on, or nil if it is now or there are no hours.
- `conversations.Service` gets `Email bool` and `Now func() time.Time` (`time.Now` without one).
- `GET /widget/away` without an identity: `{away: boolean, back?: string, email: boolean}`. `GET /widget/chats/{id}` has the same as `away`, for that chat.
- `POST /widget/visitor/email {email}`: 204. `GET /widget/chats` has `address: {typed?: string, ask: boolean}`.

- [x] `TestWidgetAway`: no hours; inside and outside them; a holiday; over the weekend `back` is Monday 09:00 in the zone of the hours; a chat's team with its own hours. Everyone away gives `away` without `back`, and a colleague who can't write or is deactivated doesn't count. In a team's chat, only its members and the assignee count.
- [x] The answer has exactly these fields. It follows the allowed sites and the off switch.
- [x] `email` is true only with sending set up and an enabled default mailbox.
- [x] `TestWidgetAddress`: stored in lower case on the visitor's lead, marked as typed, and found in `address.typed`. Changing works. A wrong one gives 400 and the 11th in 15 minutes 429. A signed-in user gets 403 and `ask: false`. After a teammate set one: 409, `ask: false` and no address in the answer. Unseen answers are queued, seen ones aren't. It is in the table of `TestWidgetChatAccess`.
- [x] Build it, run the tests, commit.

### Task 4: The stream and typing, on the server

**Files:** create `internal/live/visitors.go`, `internal/server/widget_live_test.go`. Change `internal/live/{hub,presence}.go`, `internal/conversations/visitor_write.go`, `internal/server/server.go`, `api/own.json`.

**Uses:** `Peek`, `Check`, `Network`, `goes_by_email`, `visitor:` signals.

**Produces:**
- `GET /widget/live`: an event stream with `{"kind":"changed"}` and `{"kind":"typing","chat":"…","name":"…","typing":true}`. The first event comes at once.
- `POST /widget/chats/{id}/typing {typing: boolean}`: 204. Teammates' streams get the kind `typing` with the id `<conversation>:1` or `:0`.
- `Presence` gets `toCustomer?: boolean`, and `LiveChange.kind` gets `typing`. A change of `toCustomer` alone counts as a change.

- [x] `TestVisitorStream`: an answer, closing and redacting give `changed`. A lost connection to the database gives `changed` once it is back. Both operations are in the table of `TestWidgetChatAccess`. Another visitor's chat gives nothing, and neither do a note, its file, redacting and deleting it, an assignment, snoozing, a tag, a title, presence and notifications, up to a marker that is sent after them. Teammates' streams never have the kind `visitor`.
- [x] It ends at the next check after the secret is deleted, the lead is merged, the contact is blocked or the token runs out. It doesn't renew the last use.
- [x] The 6th stream of a contact and the 201st of a network get 429, and a closed one makes room.
- [x] `TestTyping`: a teammate who may write, with `doing: "writing"` and `toCustomer`, gives `typing` with their name. Without `toCustomer`, in a conversation that goes by email or didn't begin in the widget, or without the right to write: nothing. Stopping, choosing the note and leaving give `typing: false`.
- [x] The visitor's typing reaches teammates with no text. Someone else's chat is 404, the 301st 429.
- [x] Build it, run the tests with `-race`, commit.

### Task 5: The inbox

**Files:** change `internal/conversations/{inbox,mentions}.go`, `api/own.json`, `web/src/inbox/{ConversationView,ReplyForm}.vue`, `web/src/live/usePresence.ts`, `web/src/locales/*.json`, `web/mock/*`, `internal/server/inbox_test.go`.

**Produces:**
- The inbox's conversation has `goes: "chat" | "email" | null`: null if it began neither in the widget nor by email.
- `POST /api/greetwell/1/inbox/{id}/replies {text, files, goes}`: like `…/notes`, but to the customer. 409 `goes_elsewhere` if it isn't `goes` any more.

- [x] `TestInboxReply`: it does what the compatible reply does, with the same access checks and email. With `goes: "email"` after the visitor wrote in the widget: 409 and no part.
- [x] The form says "Goes to the website chat" or "Goes by email". **It sends the `goes` from when the text was begun,** not the newest, which a live update may have changed meanwhile. If they differ, it says so at once and sends only after the person agrees. Unit test in both directions with a live update. On 409 it keeps text and files, says what changed and shows the new one. Sending again works.
- [x] `usePresence` sends `toCustomer` only while the reply has text and is chosen, and at once when that changes. Typing a note never sends it. Unit test for both.
- [x] "… is typing" shows in the open conversation, goes with the next message or after 8 seconds, and is announced politely.
- [x] Type check, unit tests, languages, commit.

### Task 6: The widget without its look

**Files:** create `widget/src/{chat,stream,rich}.ts` and `widget/test/{chat,stream,rich}.test.ts`. Change `widget/src/identity.ts`.

**Produces:**
- `createStream({ request, onEvent, onState }): { start(), stop() }`.
- `createChat({ identity, baseUrl, onChange }): Chat` with `state` (`away`, `chats`, `open`, `messages`, `unread`, `typing`, `address`, `problem`), `opened()`, `closed()`, `show(id)`, `compose()`, `older()`, `newer()`, `send({ text, files, choice })`, `retry(sentId)`, `seen(id)`, `typing(boolean)`, `setAddress(email)`, `file(id): Promise<Blob>`, `forget(): Promise<boolean>` (whether the server knows) and `dispose()`. `send` and `retry` return nothing: the message is in `messages` with its `sentId`.
- `rich(html: string, text: string): DocumentFragment`.

- [x] `stream`: reads events that arrive in pieces, also in the middle of a letter. Without a byte for 10 seconds after connecting, and after 429, it asks every 15 seconds. **Without one for 60 seconds it connects again,** and so it does when the tab becomes visible. Waits grow from 1 to 30 seconds. Hidden or stopped, no connection stays. Fake timers.
- [x] **After `begin` and the first message, `chat` connects the stream again.** One that a signed-in user opened before they had a contact belongs to nobody, and would tell them nothing.
- [x] `chat`: an unsent message shows as `sending`, then `failed` with its text and files, and `retry` uses the same id. `begin` comes right before the first message. `visitor_unknown` on the first try of a new chat makes a new identity and tries once more. On a later try, and in an open chat, it asks. After 429 it says when to go on.
- [x] On `changed` it loads from the oldest message it shows, so a removed one goes too. Two of them with one server: what one sends shows in the other once, and seeing it in one clears `unread` in both.
- [x] Closed and visible: a check each minute, only with a stored secret or after a first answer with `chats: true`. Hidden: none. Before anyone wrote: no request besides the first check of a signed-in user, and nothing stored.
- [x] `sessionStorage` has only the chat's id and that it was open. `forget` and `shutdown` remove it, and it works without storage.
- [x] `forget` tries the server twice. The browser forgets in any case, the old secret is never used again, and writing afterwards makes a new visitor.
- [x] `seen` is sent only if the widget is open and the tab visible, and only forward. `typing(true)` every 5 seconds while the text changes, and `typing(false)` once after that.
- [x] `rich`: only `P B I U S CODE PRE BLOCKQUOTE UL OL LI BR HR`, headings as paragraphs, and links to `http`, `https`, `mailto` and `tel` with `noopener noreferrer` in a new tab. Never `innerHTML`. Where the page forbids parsing (Trusted Types), it shows the text.
- [x] Type check, sizes, commit.

### Task 7: What the visitor sees

**Files:** create `widget/src/view.ts`, `widget/test/view.test.ts`. Change `widget/src/{widget,styles,i18n}.ts`, `widget/test/widget.test.ts`.

**Uses:** `createChat`, `rich`.

- [x] **The start page says when a message wasn't sent.** `chat` keeps a message that failed after the person left the chat. The start page shows "Not sent" at that chat, or at "New message" if it has no chat yet, and opening it shows the message with "Try again". Nobody is left to believe that it arrived. `chat.ts` may get what this needs. A test for both.
- [x] The start, the chat and writing as the spec draws them, in the colours of the settings, left and right, in light and dark, and from 320 px. Without chats it opens with writing.
- [x] Messages with name and time, day lines, "Answered by email", "Chat closed", "Message removed", "Sending", "Try again", buttons for the newest options, and older ones on scrolling up without a jump. New ones scroll down only if the end was visible.
- [x] **A chat opens at the first unread answer. `seen` gets an answer only once it was inside the visible part,** so scrolling down a long chat marks them one after the other, and an answer below the edge still gets its email.
- [x] Files by button, pasting and dropping, with the limits checked before sending. Pictures as `<img>` from a blob, with the file's name if that fails. **Everything else only through a link with `download`, from a blob of the type `application/octet-stream`.** Blobs are released.
- [x] Away with "back" in the visitor's zone and language. The address as an optional field while away, and after the first message otherwise. Never if `email` is false or `ask` is false.
- [x] "Forget this device" with a question inside the widget, only for visitors who aren't signed in. If the server couldn't be told, it says so. A lost chat as the spec says, with the text kept. Someone blocked gets one neutral sentence and no field.
- [x] The dot on the launcher, and its label. It shows no dot for what is being read.
- [x] **Keys from the widget don't reach the page,** and Escape and Tab still work. **Enter while composing doesn't send.** Shift+Enter makes a new line.
- [x] Messages are in a `log`, announced once. The focus moves sensibly between start and chat, and back to the launcher.
- [x] Unit tests for each line above. Type check, sizes, languages, commit.

### Task 8: In the browser, and finish

**Files:** create `web/e2e/chat.spec.ts`. Change `docs/privacy.md`, `docs/widget-identity.md`, `docs/email.md`, `docs/compat/decisions.md` (from 83), `CHANGELOG.md`, `README.md`.

- [x] On desktop and phone, with the page on another origin: a visitor writes, a teammate sees it and types, the visitor sees that, then the answer and a file. A note changes nothing. The visitor goes to another page and is still in the chat, comes back later and finds it, then forgets the device. The keyboard alone is enough.
- [x] `checkPage` with axe for the start, the chat and writing, also in Hebrew.
- [x] A page with a strict policy for pictures and Trusted Types: no error, and the chat works with names and text.
- [x] The documents: no "Chat isn't available yet". What the browser keeps and when it asks the server, typed addresses, the email side, and two contacts for one person. What a proxy needs for the stream.
- [x] Review the whole branch against the spec once more, with "can someone see something they shouldn't" first.
- [x] Merge `main`, push, open the pull request with `Closes #20`, and wait for `gate`.
