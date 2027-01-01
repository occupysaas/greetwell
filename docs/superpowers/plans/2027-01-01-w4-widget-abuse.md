# W4: Limits and spam checks, implementation plan

> **For agents:** build this task by task with superpowers:subagent-driven-development or superpowers:executing-plans.

**Goal:** nobody can fill the inbox or the disk through the widget, and a blocked visitor isn't back a minute later, while people who need help notice nothing.

**Architecture:** limits for writing are counted in the transaction of the message, limits for reading in memory. A network is known only as a keyed hash. Blocking one adds a row that every anonymous message is checked against. A check in the background tells administrators about floods through the notifications that exist.

**Tech stack:** Go, PostgreSQL 18, TypeScript without packages in the widget, Vue in the app. Nothing new.

**Spec:** [W4 design](../specs/2027-01-01-w4-widget-abuse-design.md)

## Rules for every task

- All numbers are those of the table "Limits" in the spec. 1 MB is 1,048,576 bytes of the decoded files.
- No address of a network and no hash of one in an answer, export, webhook, log entry or the server's output.
- Every refusal by a limit is 429 with `Retry-After`. Every refusal by a block is 403 `blocked`.
- A hidden network (`auth.Service.Network` is empty) is never counted, kept or blocked.
- Locks: conversations in the order of their ids, then contacts, then counters in the order of their keys.
- `loader.js` stays within 3 KiB and `widget.js` within 25 KiB, gzipped.
- All texts in en, de, fr, he and pt-BR. Commits with `git commit -s`. The migration takes the next free number when it merges, now `0021`.
- Each task that changes an answer or an operation changes `api/own.json` and runs `npm run generate` in `api/`. In `access_test.go`, operations that need a right never go into `open`. In `privacy_test.go`, operations that are logged are exercised, and never go into `unlogged`.
- Nothing asks the pool for a second connection inside a transaction. The hash of the network is worked out before it begins.
- Every 429 and 403 of the widget is readable on another site, and `Access-Control-Expose-Headers` names `Retry-After`, also for the settings, help search and the stream.
- No required test measures time. Tests change times in the database or set a clock.

## Decisions

- **The network of a visitor has a table of its own,** not columns of `contacts`. Writing there would tell the inbox about a change with every message, and deleting or merging the contact removes the row by itself.
- **The dialog gets a mark for the network,** a random value in `visitor_networks`. It stays while messages come from the same network without a gap of 24 hours, and is new otherwise, also when someone comes back to an earlier network.
- **A block takes over the earliest `since` that is active for its network.** Otherwise, unblocking A would let in those who began a chat between the blocks of A and B. Blocks of one network are written one after another, under an advisory lock.
- **Writing for the widget gets a counting function of its own.** `take` stays for passwords, secrets and the other limits: it stops at the first full counter and ends at a million, which doesn't work for bytes.
- **Floods on two days are two notifications,** also if the first is unread.
- **Whether a proxy hides networks** is judged by the administrator's own request to the page, which comes through the same proxy.
- **Blocks outlive the contact** they were for, without a name. They also outlive a merge.
- **The chat that exempts someone** must have begun in the widget before the network was blocked without a gap. The time is the conversation's, and the visitor must still be in it.
- **A program is told from other bad messages** by 400 with the message `program` and `fields.files`, the positions beginning with 0, separated by commas.
- **An update of an old server:** chats from before it count as begun by someone who wasn't signed in, and running counters end after 15 minutes as before.

## Review focus

Each has a test in the task named.

- A school's pupils share one address and one of them misbehaves: the others with an earlier chat still get answers (2).
- A visitor writes a long message, attaches a program and is refused: the text is still there, also in a first message (3).
- A teammate has the dialog open while the visitor moves from home to work (2).
- Someone hits the daily limit at 23:50: the widget doesn't name a time of day that looks like today (3).
- An administrator has the only flood notice unread and loses the role: the number on the bell goes back to 0 (4).

## Tasks

### Task 1: Counting

**Files:** create `internal/store/migrations/0021_widget_abuse.sql`, `internal/auth/{reads,writes}.go` and a test, `internal/server/widget_limits_test.go`. Change `internal/auth/limits.go`, `internal/live/visitors.go`, `api/own.json`, the tests that age counters, `internal/widgetauth/{visitor,handlers}.go`, `internal/conversations/{visitor,visitor_write,visitor_away}.go`, `internal/widget/widget.go`, `internal/articles/app.go`.

**Produces:**
- The whole migration of W4:
  - `sign_in_attempts.ends timestamptz NOT NULL`, filled with `since` and 15 minutes, with an index instead of the one on `since`. `failures` becomes `bigint`.
  - `widget_key (key bytea NOT NULL)` with at most one row.
  - `visitor_networks (contact_id text PRIMARY KEY → contacts ON DELETE CASCADE, network bytea NOT NULL, mark text NOT NULL, at timestamptz NOT NULL DEFAULT now())`.
  - `network_blocks (id bigint identity PRIMARY KEY, network bytea NOT NULL, contact_id text → contacts ON DELETE SET NULL, by bigint → users (number) ON DELETE SET NULL, since timestamptz NOT NULL, until timestamptz NOT NULL, UNIQUE (network, contact_id))`.
  - `conversations.widget_anonymous boolean NOT NULL DEFAULT false`, true for those that are `from_widget` already, with a partial index on `created_at`.
  - `notifications.conversation_id` and `part_id` may be NULL, both exactly for the new kind `flood`. `notification_settings` knows it too.
  - `widget_flood (reported_at timestamptz)` with exactly one row.
- `(s *auth.Service) NetworkHash(ctx, r) ([]byte, error)`: HMAC-SHA256 with the key, which the first call makes, also if two servers do it at once. Nil if the network is hidden.
- `(v widgetauth.Visitor) Key() string`: `user:` and the external id, or `contact:` and the id.
- `(s *auth.Service) LimitMessage(w, tx, network []byte, who string, signedIn bool, files int, bytes int64) error` and `LimitVisitor(w, tx, network []byte) error` for a new one. Both look at all counters, name the longest wait, and charge nothing if one is full.
- `(s *auth.Service) LimitRead(w, r, kind, who string, visitor, network int) error`, with the kinds `read`, `file`, `settings`, `away` and `help`.

- [x] `TestDailyLimits`: with counters set just below each limit for 24 hours, the next message passes and the one after gets 429 with the time that is left. For files it is the bytes that count: 90 MB used and a file of 9 MB passes, then 2 MB are refused and 1 MB passes. New visitors: 201 is refused. Only the counter that is tested is set, so that no shorter one refuses first. After `ends`, each works again. The old limits of 15 minutes stay, and the longest wait is the one that is named.
- [x] `TestLimitsCountOnlyWhatHappened`: a refused message, one that is too large, the same `sentId` again and a failed new visitor change no counter. Two different visitors of one network at the same moment with room for one: one passes. Wrong secrets still count, as in `TestVisitorGuesses` or what it is called now.
- [x] `TestSignedInLimits`: in a network whose limits for 24 hours are used up, a signed-in user writes and a visitor doesn't. The user's message doesn't count for the network. Two users without a contact have separate limits for reading.
- [x] `TestCountersEnd`: a sign-in that cleans up leaves a counter of 24 hours alone and removes one that ended.
- [x] Tests that age counters move `ends` too. What they check stays as it is.
- [x] Reading, with one server for all requests: each operation at its limit, on a clock that the test sets. `Retry-After` is exposed for each, and for the stream. `settings`, `away` and `help` are separate. Downloads are separate from reading. The preflight request isn't counted. With 100,000 counters, one more removes the oldest, and ended ones go first. `-race`.
- [x] `TestNetworksStaySecret`: after every limit of the widget was hit, the log has neither the address nor the hash. The counters of the widget can't be found by the plain SHA-256 of an address. Those of signing in stay as they are.
- [x] A hidden network: no counter and no key for it, and the visitor's own limits work.
- [x] Build it, run the tests of `auth`, `widgetauth` and the widget's in `server`, commit.

### Task 2: Blocking a network

**Files:** create `internal/contacts/block.go`, `internal/widget/networks.go`, `internal/server/widget_block_test.go`. Change `internal/contacts/{contacts,contact,app}.go`, `internal/widgetauth/handlers.go`, `internal/conversations/visitor_write.go`, `internal/audit/audit.go`, `internal/retention/retention.go`, `api/own.json`, `web/mock/*`.

**Uses:** the tables, `NetworkHash`.

**Produces:**
- `widgetauth.Stopped(ctx, tx, network []byte, contact string) (bool, error)`: whether the network is blocked for this visitor. An empty contact is a new one.
- A message of a visitor who isn't signed in saves the network in `visitor_networks`, in its transaction. A hidden one deletes the row, and so does becoming a user.
- `conversations.widget_anonymous` is set when such a visitor begins a chat.

| Operation | Body | Answer |
|---|---|---|
| `GET /api/greetwell/1/contacts/{id}` | | gets `network: string \| null`, the mark. Null if it is older than 24 hours |
| `POST /api/greetwell/1/contacts/{id}/block` | `{network?: string}` | 204. 409 `network_changed` if the mark isn't the one of now, and then nothing is blocked |
| `DELETE /api/greetwell/1/contacts/{id}/block` | | as now, and removes this contact's blocks of networks |
| `GET /api/greetwell/1/widget/networks` | | `{hidden: boolean, networks: [{id, until, blocks: [{contact: {id, name?} \| null, by: string \| null, until}]}]}`, administrators only. `id` is the newest block's, `until` the latest |
| `DELETE /api/greetwell/1/widget/networks/{id}` | | 204, removes all active blocks of the network that this block is for. 404 if it isn't active |

- [x] `TestBlockNetwork`: visitor V writes and is blocked with the network. From there 403 `blocked`: a new visitor, one whose secret is older but who never wrote, and one who began a chat on another network after the block, also for replying in it. Not refused: one with an earlier chat, a signed-in user, another network, and `GET` of settings and away. With `until` in the past all of them can write, and V still gets 403 until unblocked.
- [x] `TestBlockTwice`, each on its own data: A and B are blocked from one network, and C began a chat between. After unblocking A, and after A's block ended, the network is still blocked, also for C. Blocking again for B renews `until` and keeps `since`. After a gap and a new message, `since` is new. Lifting by the administrator removes both. Deleting A keeps the block, without a name.
- [x] `TestBlockChangedNetwork`: another network, a hidden one, 25 hours, another network and back, and 25 hours and a new message from the same one each give 409, and the contact isn't blocked either. A second message from the same network keeps the mark. A contact that is blocked already can get the block of the network too, and renew it. Another contact's mark is refused.
- [x] `TestBlockAccess`: without the right to edit contacts 403, a teammate for the list and for lifting 403, an API token as for other operations of the app. The mark differs between two contacts in one network. The compatible `POST /contacts/{id}/block` answers as before and blocks no network.
- [x] The log has `network_blocked` and `network_unblocked` with the contact as the subject, or none if it is deleted, and no label: one entry for each block. Nothing of the network is in the export, a webhook, the compatible contact or an answer.
- [x] `hidden` is true behind a proxy that isn't named, and false otherwise. `retention.Clean` deletes networks after 24 hours and blocks that ended.
- [x] A stream of a blocked visitor ends at its next check, as in W3. A merge, a message and a block for one contact at once, 20 times with `-race`, all end.
- [x] Build it, run the tests, commit.

### Task 3: Programs, and what the widget says

**Files:** change `internal/files/files.go` and its test, `internal/conversations/visitor_write.go`, `widget/src/{chat,identity,view,widget,i18n}.ts` and their tests, `internal/server/widget_limits_test.go`.

**Produces:**
- `files.Program(name string, data []byte) bool`, by the spec's lists. `files.New` doesn't call it, because teammates and email use that too.
- `chat.ts`: a rejected message waits with the chat it was for, or with the unsaved first message: `returned(): { text: string, files: File[], rejected: string[] } | undefined` for the field that is shown, which also takes it away.
- `checked()` keeps `fields` of an error, and `send` on the server passes the error for programs through instead of `badMessage`.

- [x] `TestProgram`, a table: every ending in the spec, `Invoice.PDF.EXE`, `a.exe.`, `a.exe `, a direction mark inside the ending, as in `a.e<U+202E>xe`, a PE, an ELF, both Mach-O orders and a script, each called `report.pdf`: true. A PDF, a PNG, a ZIP, a DOCX, an empty name, a text that begins with `MZ`, an `MZ` whose header points outside the file, `notes.sh.txt` and a file called `exe`: false.
- [x] `TestWidgetRefusesPrograms`: 400 `program` with `fields.files` `"0,2"` for three files, and `"1"` for two with the same name of which only the second is a program. Nothing is saved or counted. The same file from a teammate and by email passes.
- [x] After `program`, the message leaves the list. Its text and the other files go into the message field, before what was typed meanwhile. The view names the rejected files and says "Programs can't be sent. Put it in a ZIP file if the team asked for it." This works for a first message too. If another chat is shown, it waits for its own, and two that wait don't replace each other.
- [x] With a wait of more than an hour: "You've reached today's limit. Try again tomorrow." Otherwise as now. Text and files stay in both cases.
- [x] A 403 `blocked` while a new visitor is made shows "Chat is unavailable.", and the same for a first message. It shows no "Forget this device" and no retry. After signing in there, chatting works.
- [x] If the settings answer 429, the widget waits for `Retry-After` and asks again, and a `shutdown` meanwhile stops that, also while a request is on its way. Commands must work before the settings are there. Every other failure is as now. Fake timers.
- [x] Type check, unit tests, sizes, languages, commit.

### Task 4: Floods

**Files:** create `internal/widget/flood.go`, `internal/server/widget_flood_test.go`. Change `internal/notifications/{tell,list,email}.go`, `cmd/greetwell/main.go`, the texts of emails, `api/own.json`, `web/src/notifications/*`, `web/src/locales/*.json`, `web/mock/*`.

**Uses:** `widget_anonymous`, `widget_flood`, the kind `flood`.

**Produces:**
- `notifications.TellFlood(ctx, tx, count int) error`, to active administrators.
- `widget.Floods{DB, Now}` with `Check(ctx) error` and `Run(ctx)`, every 5 minutes.
- A notification of the kind `flood` has `conversation: null` and the number in `count`. `NotificationSettings.choices.flood` is there only for administrators.

- [x] The check locks the row of `widget_flood`, and writes the notices and the time in one transaction.
- [x] `TestFlood`: 49 in the last hour tell nobody, 50 do if the week before is quiet. With 1,680 in the week before (10 in an hour), 50 don't and 51 do. Chats of signed-in users, by email and by the API don't count. Visitors who signed in after writing do. A second check within 24 hours tells nothing, and two at once tell once.
- [x] `TestFloodNotices`: only active administrators get it, by their choice, and the usual one is `all`. The list, the number, marking as read, "read up to here", the pop-up and the email work, also together with other kinds. The email links to **Team → Widget**. After losing the role or being deactivated: not in the list, the number, the settings or an email. "Read up to here" on a newer notice of another kind then leaves the hidden one unread in the database. Floods on two days give two.
- [x] A teammate who isn't an administrator sees no choice for it, and sending one gives 400. All tests of notifications pass unchanged.
- [x] The app shows "Unusually many new chats from the widget: 73 in the last hour" and opens **Team → Widget**. Unit test for the text and the link.
- [x] Build it, run the tests, type check, languages, commit.

### Task 5: The app

**Files:** create `web/src/contacts/BlockDialog.vue`, `web/src/admin/BlockedNetworks.vue` and a test for each. Change `web/src/contacts/ContactProfile.vue`, `web/src/admin/{WidgetSettings,LogList}.vue`, `web/src/locales/*.json`, `web/mock/*`.

**Uses:** the operations of task 2.

- [x] **Block** opens a small dialog, closed only by its X or an action: what blocking does, and the box "Also stop new visitors from this network for 24 hours" with the hint "Others in the same office or on the same mobile network may be stopped too." It isn't ticked. Without a mark it isn't there. For a contact that is blocked already, and only with a mark, the actions have **Block the network** besides **Unblock**, with the same dialog and no box. The contact is read again when the dialog opens.
- [x] On 409 `network_changed` the dialog stays, says "This visitor now writes from another network. Check again before you block it.", reads the contact again and unticks the box. Sending then needs another click. Other errors keep the dialog and its tick.
- [x] **Team → Widget** has the section "Blocked networks": for each network its blocks with the contact as a link or "Deleted contact", who did it and when it ends, and **Lift** with a question before. Empty: "No network is blocked." Loading and errors as in `WidgetSecrets`.
- [x] With an empty list of sites, also while the widget is off: "Any website can use your widget. List your sites to change that", with the button that opens the settings. With `hidden`: "A proxy hides where visitors come from, so limits for networks don't work. Name it in GREETWELL_PROXIES."
- [x] The log names both new actions.
- [x] Type check, unit tests, languages, commit.

### Task 6: The browser, and the documents

**Files:** change `web/e2e/widget.spec.ts`, `docs/{privacy,widget-identity,install}.md`, `docs/compat/decisions.md`, `CHANGELOG.md`, `README.md` if it needs it.

- [x] In the group "Website chat", desktop and phone: a visitor writes, and a teammate blocks them with the network by keyboard. A **new browser context** for a new visitor: `POST /widget/visitor` answers 403 `blocked`, and it shows "Chat is unavailable." The administrator lifts it in a context of their own, the visitor loads the page again, and the message goes through. The block is removed at the end even if the test fails, because the tests share one server and one network. **This test runs where no other chat test runs at the same time.** Locally, desktop and phone run one after the other or with a server and database each, as in CI.
- [x] A visitor sends a program with a text: the sentence shows, the text stays, and sending without the file works.
- [x] axe finds nothing in the dialog and the page, in English and Hebrew.
- [x] `docs/privacy.md`: what is kept of a network, how long, who can work it out, and counting. `docs/widget-identity.md`: limits, blocking, programs, and that the list of sites binds only browsers. `docs/install.md`: what stops working if `GREETWELL_PROXIES` is missing.
- [x] The decisions of the spec with the next free numbers, and the changelog.
- [x] Tick off this plan. Merge `main`, run the tests of what changed, open the pull request with `Closes #21`, and wait for `gate`.
