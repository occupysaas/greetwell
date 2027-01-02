# E2: Send from the customer's own domain, implementation plan

> **For agents:** build this task by task with superpowers:subagent-driven-development or superpowers:executing-plans.

**Goal:** an administrator sees whether a mailbox's emails carry a valid signature of its own domain and come back, and what to change if not. Nothing that is sent today stops.

**Architecture:** `internal/mailbox/domain.go` looks up records and judges them, with its lookups given from outside. `internal/mailbox/check.go` sends the test email, recognizes it in `Ingest` and keeps what was found. The result is worked out from those facts whenever it is read, so that time alone can change it. The app has all the sentences.

**Tech stack:** Go, PostgreSQL 18, Vue. New: `github.com/emersion/go-msgauth` v0.7.3 (MIT), only `dkim`. `golang.org/x/net/publicsuffix` is in a module we have.

**Spec:** [E2 design](../specs/2027-01-01-e2-sending-domains-design.md)

## Rules for every task

- **A check never changes what is sent or received otherwise.** `EnqueueReply`, `Worker` and the rules for ignored emails stay as they are.
- A lookup that fails or takes too long is `unknown`, never a problem. A name that doesn't exist is an answer (`net.DNSError.IsNotFound`).
- No lookup and no sending inside a database transaction. No test uses the network or measures time: lookups and the clock come from outside.
- Text from records, signatures and mail servers is cut to 500 characters, loses control characters, and is shown as text.
- Names are looked up with a dot at the end, so that the server's own search domains don't apply.
- All texts in en, de, fr, he and pt-BR. Commits with `git commit -s`. The migration takes the next free number when it merges, now `0023`.
- Changed operations go through `api/own.json` and `npm run generate` in `api/`, and into `web/mock`. In `access_test.go` they never go into `open`.
- Sources are the RFCs that the spec names. Examples are made up and use `example.com` and its like.

## Decisions

- **The code's address** is `reply+check-` and 26 characters of base32, from 16 random bytes. It is looked for before `ParseReplyAddress`, which could read `check` as a number.
- **Ready needs facts, not their absence:** the email came back, its signature is valid and fits, and no row is a problem. If a row other than the signature is `unknown`, and nothing is a problem, the result is `incomplete`.
- **Several signatures:** the best one counts: valid and fitting, then valid, then unknown, then not valid.
- **A signature fits** if its `d=` has the same organizational domain as the mailbox's address, or is the same domain under `adkim=s`.
- **The signature covers the sender:** one that leaves out `From`, or covers only a part of the text (`l=`), isn't valid here.
- **The check runs within the request.** It first saves the row with the code, then sends and looks things up side by side, then saves what it found if the row still has the same code or has been answered by it. So a test email that is back before the request ends loses nothing. Closing the page doesn't stop it.
- **A mailbox without a mail server, or a disabled one,** gets `not_sent` for the test email with the reason `no_server` or `disabled`, and the result is at best `incomplete`.
- **No entry in the log.** A check changes nothing that anyone relies on. It goes into `unlogged` with that reason.

## Review focus

Each has a test in the task named.

- The test email arrives before the request that sent it has ended (2).
- An administrator changes the address while a check is under way: nothing of the old one is saved (2).
- The mail system adds a footer, so the signature is no longer valid: the row says "changed on the way", not "missing" (1, 2).
- DNS is down: nothing is red, and answers go out (1, 2).
- A very long record on a phone, in a Hebrew page (3).

## Tasks

### Task 1: Records and the result

**Files:** create `internal/mailbox/domain.go`, `internal/mailbox/domain_test.go`. Change `go.mod`, `go.sum`.

**Produces:**
- `type Lookups interface { LookupTXT(ctx, name string) ([]string, error); LookupMX(ctx, name string) ([]*net.MX, error); LookupIPAddr(ctx, name string) ([]net.IPAddr, error) }`. `*net.Resolver` fits it.
- `type Record struct { State, Name, Found string }` with the states `ok`, `missing`, `several`, `anyone` (SPF), `address_only`, `refuses_mail` (MX) and `unknown`. `Name` is where the record belongs.
- `type Records struct { SPF, DMARC, MX Record; Policy string; Strict bool }`. `func readRecords(ctx, l Lookups, domain, replyDomain string) Records`, all lookups side by side, 10 seconds together.
- `type Signature struct { State, Domain, Detail string }` with the states `valid`, `invalid`, `missing`, `unknown`. `func readSignature(ctx, l Lookups, raw []byte, domain string) Signature`.
- `func fits(signer, domain string, strict bool) bool`.
- `type facts struct { started time.Time; arrived *time.Time; notSent, sendError string; signature *Signature; records *Records }` and `func (f facts) result(now time.Time, domain string) (result string, letter string, signature string)`. Results: `waiting`, `ready`, `attention`, `incomplete`. Letter: `waiting`, `arrived`, `lost`, `refused`, `not_sent`. Signature: `ok`, `other_domain`, `invalid`, `missing`, `unknown`, `pending`.

**Steps:**
- [x] Tests for records, as a table: each state of each row in the spec. SPF: `v=spf1 -all`, other TXT records beside it, two SPF records, `all` and `+all` in any case. DMARC: on `mail.example.co.uk` the record of `example.co.uk` counts, its own comes first, `adkim=s`, `p=reject`. MX: `.` refuses, no MX but an address, neither. Not found, a failure and a timeout for each.
- [x] Tests for signatures, made with `dkim.Sign` and keys in the test: RSA and Ed25519, by the domain, by `mail.example.com` for `example.com` with and without strict, by another domain, two at once, body changed, `From` not signed, `l=` set, a key that is gone, a lookup that fails, none, and six.
- [x] Tests for the result: each line of the table in the spec, and 15 minutes to the second.
- [x] See them fail, build it, see them pass: `go test ./internal/mailbox -run 'Records|Signature|Result'`.
- [x] Run the licence check of CI for `./cmd/greetwell`. Commit.

### Task 2: The check

**Files:** create `internal/store/migrations/0023_mailbox_checks.sql`, `internal/mailbox/check.go`, `internal/server/mailbox_check_test.go`. Change `internal/mailbox/{service,ingest}.go`, `internal/server/server.go` and where its settings are made in `cmd/greetwell/main.go`, `internal/server/{access,privacy}_test.go`, `api/own.json`, `web/mock/*`.

**Consumes:** everything that task 1 produces.

**Produces:**
- `mailbox_checks (mailbox_id bigint PRIMARY KEY → mailboxes ON DELETE CASCADE, code_hash bytea NOT NULL, started_at timestamptz NOT NULL, arrived_at, not_sent text, send_error text, signature jsonb, records jsonb)`. A trigger on `mailboxes` deletes the row when `address` or `reply_domain` changes.
- `Service` gets `Mail *mail.Sender` and `Lookups Lookups` (`net.DefaultResolver` if nil).
- `MailboxView.Check *CheckView` in every answer with a mailbox, `null` before the first check:

```json
{"result":"attention","started_at":1798761600,
 "letter":{"state":"arrived","reason":"","detail":""},
 "signature":{"state":"other_domain","domain":"mailer.example.net","detail":""},
 "spf":{"state":"missing","name":"example.com","found":""},
 "dmarc":{"state":"ok","name":"_dmarc.example.com","found":"v=DMARC1; p=reject","policy":"reject"},
 "mx":{"state":"ok","name":"mail.example.com","found":"mx.example.com"}}
```

- `POST /api/greetwell/1/mailboxes/{id}/check`, `checkMailbox`, no body, only administrators: 200 with the mailbox, 404, 429 within a minute of the last one.
- `func (s *Service) tested(ctx, mailboxID int64, raw []byte, msg ParsedMessage) (bool, error)`, called in `Ingest` before its transaction. `IngestResult.Status` gets `"checked"`.

**Steps:**
- [x] Tests through the server and `mailtest`, with the letter signed by the test and given to `/inbound`: it comes back signed and the result is `ready`. Unsigned, changed, by another domain. Late after 15 minutes, and after 24 hours. Twice, with an old code, at another mailbox, while the mailbox is disabled: these go the usual way, and the result stays.
- [x] None of them makes a conversation, contact, notification, line in the outbox or under Ignored emails. The letter has no `Reply-To` of a conversation, has `Auto-Submitted: auto-generated`, and goes from the mailbox's address.
- [x] The letter is back before the request ends. The address changes meanwhile. Two requests at once: one letter, one 429. The mail server refuses it, and its answer is shown. No mail server.
- [x] With `attention` and with lookups that all fail, an answer to a customer still goes out.
- [x] A teammate who isn't an administrator, and an API token, get what the other operations for mailboxes give them. Nothing shows the code.
- [x] See them fail, build it, see them pass. `npm run generate`, the contract tests, `go vet`. Commit.

### Task 3: The page

**Files:** create `web/src/admin/MailboxCheck.vue`, `web/src/admin/MailboxCheck.test.ts`. Change `web/src/admin/EmailPage.vue`, `web/src/locales/*.json`.

**Consumes:** `Schemas['Mailbox']['check']` and `checkMailbox` from task 2.

**Steps:**
- [x] Each mailbox has its result as a word, not only a colour, with its time, the button "Check: name", and "Details". After saving a new mailbox the page says that checking is the next step once incoming mail is set up.
- [x] Details: a list of the five rows. Each has a name, a word for its state, a sentence on what it means, and what to do. A record has its place, what is there now, and a button to copy the one to add: for DMARC the whole record, for the others the sentence says who knows it.
- [x] The sentences of the spec are there: SPF says what Greetwell can't know, a missing signature says when it is a false alarm, and with a policy of `quarantine` or `reject` and no fitting signature it says what will happen.
- [x] While it waits, the page reads the list again every 5 seconds, only in a visible tab, and stops after 15 minutes or when it is left. A new result is announced once. The focus stays where it is.
- [x] 429 says to wait a minute. Errors keep the last result.
- [x] Unit tests: every result and every state has its sentence, unknown text with `<b>` is shown as text, waiting stops. Then type check, `npm test`, `npm run check:locales`. Commit.

### Task 4: The browser, and the documents

**Files:** change `web/e2e/email.spec.ts`, `docs/{email,compat/decisions}.md`, `CHANGELOG.md`, `NOTICE` if the licence of the package asks for it.

**Steps:**
- [x] Desktop and phone: an administrator checks a mailbox with the keyboard and reads the details, in English and Hebrew, at 320 pixels. Axe finds nothing. The test server has no mail server, so the records and letters for the other states come from a route in the test.
- [x] `docs/email.md`: "Check a mailbox" after the round trip, with each result, what to do, and what a check can't know. Step 3 points to it.
- [x] The decisions with the next free numbers: warn and never block, a test email instead of asking for a selector, what counts as Ready. The changelog.
- [x] Tick off this plan. Rebase or merge onto `main` once V6 is merged, renumber the migration if needed, run the tests of what changed, open the pull request with `Closes #24`, and wait for `gate`.
