# E1: Answer by email, implementation plan

Spec: `docs/superpowers/specs/2026-12-30-e1-email-channel-design.md`
Issue: [#23](https://github.com/occupysaas/greetwell/issues/23)
Branch: `e1-email`

## Steps

1. **Migration (`internal/store/migrations/0015_mailbox.sql`)**
   - Add `mailboxes`, `email_messages`, `email_outbox`, `ignored_emails`, indexes, and
     `conversations.mailbox_id`.
   - Keep `0014` free for R1 (`#63`).

2. **Audit & SMTP primitives (`internal/audit`, `internal/mail`)**
   - Add `MailboxAdded`, `MailboxChanged`, `MailboxDeleted` audit actions under `settings`.
   - Add `Sender.SendRaw(ctx, envelopeFrom, to, data)` and `Sender.Host()` to `internal/mail`
     reusing existing TLS/STARTTLS/OAuth SMTP transport.

3. **Conversations bridge (`internal/conversations/email.go`, `conversations.go`, `write.go`)**
   - Add `StartEmail` and `AppendEmail` calling `start`, `open`, `talk.add`, `talk.reopened`,
     `talk.handOver`, and `talk.store` directly so V7 response-target clocks and N1
     notifications fire automatically.
   - Add `OnPublicReply` and `OnCustomerActivity` callbacks on `conversations.Service` invoked
     inside transactions (strictly gated on `p.public && p.kind != "note" && p.author.kind == "admin"`
     for `OnPublicReply`).

4. **Mailbox package (`internal/mailbox/`)**
   - `replyaddr.go`: 128-bit HMAC-SHA256 base32 reply-to address builder & constant-time
     verifier (`<= 64` char local-part).
   - `parse.go`: size/depth/part-bounded RFC 5322 + MIME parser, RFC 2047 header decoding,
     signature & quote stripping, `richtext.Clean` HTML sanitization, and `files.New`
     attachment handling.
   - `suppress.go`: N1 notification reply, self-sender, DSN bounce, `Auto-Submitted`,
     `Precedence`, and `X-Auto-Response-Suppress` classifier.
   - `ingest.go`: deduplication, ignored-email recording, contact lookup/creation, strict
     2-tier sender-verified threading (no sender+subject fallback), and conversation ingestion.
   - `sender.go`: `EnqueueReply`, `CancelHandoff`, RFC 5322 customer reply builder reading
     strictly from `customer_parts`/`customer_files`, and `Worker` (`Run`/`SendDue`).
   - `service.go`: admin CRUD, token rotation, ignored-emails list, and Bearer-authenticated
     inbound endpoint.
   - `mailbox_test.go`: unit + Postgres 18 tests covering all 4 maintainer review points
     (stranger spoofing on both missing headers and stolen Message-ID, 128-bit HMAC reply
     address length & verification, ignored emails recording, V7 clocks, N1 notification
     replies, private notes never emailed, widget-to-email handoff, untrusted HTML/attachments).

5. **Server wiring & API contract (`internal/server`, `cmd/greetwell`, `api/`)**
   - Wire `mailbox.Service`, `OnPublicReply`/`OnCustomerActivity`, and `mailbox.Worker` into
     `internal/server/server.go` and `cmd/greetwell/main.go`.
   - Add `../mailbox/*.go` to `declared()` in `internal/server/server_test.go`.
   - Describe all `/api/greetwell/1/mailboxes*` endpoints & schemas in `api/own.json` and run
     `npm run generate` in `api/` + `go generate ./...`.
   - Add `internal/server/mailbox_test.go` testing admin RBAC (`401`/`403`), inbound auth,
     end-to-end SMTP delivery via `mailtest`, and ignored-email visibility.

6. **Web UI, locales, mock server & Playwright E2E (`web/`)**
   - Add `web/src/admin/MailboxList.vue` and `web/src/admin/MailboxForm.vue`, wire into
     `TeamPage.vue` (`email` tab).
   - Add complete translations to `en.json`, `de.json`, `fr.json`, `pt-BR.json`, `he.json`.
   - Add mock server handlers in `web/mock/handlers.ts` and examples in `web/mock/server.test.ts`.
   - Add `web/e2e/email.spec.ts` covering desktop + phone, axe-core, dark mode, and RTL `he`.

7. **Full local verification**
   - Ephemeral Postgres 18 (`15439`, `--tmpfs /var/lib/postgresql:rw,size=512m`, `EXIT` trap).
   - `./scripts/check-dco.sh upstream/main HEAD`, `gofmt`, `go vet ./...`,
     `go generate ./... && git diff --exit-code`, `go test -race -count=1 ./...`.
   - Web `typecheck`, `check:locales`, `check:licenses`, `npm test`, `npm run build`, and
     Playwright E2E.
