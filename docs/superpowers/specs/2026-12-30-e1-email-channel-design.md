# E1: Answer by email, design

- **Issue:** [#23](https://github.com/occupysaas/greetwell/issues/23)
- **Status:** Approved by the maintainer on 2026-12-30 with four required revisions
  ([#8229748083](https://github.com/occupysaas/greetwell/issues/23#issuecomment-8229748083),
  [#8240974053](https://github.com/occupysaas/greetwell/issues/23#issuecomment-8240974053)).
- **Source:** Built clean-room from open IETF standards (RFC 5322 Internet Message Format,
  RFC 2045–2049 MIME, RFC 3834 Automatic Responses to Electronic Mail, RFC 3464/6522
  Delivery Status Notifications, RFC 5321 SMTP local-part limits) and Greetwell's existing
  packages (`internal/conversations`, `internal/mail`, `internal/richtext`, `internal/files`,
  `internal/notifications`, `internal/access`, `internal/audit`). No external proprietary code
  or documentation was copied.

## Goal

Customers can write to a support email address and have their message become a Greetwell
conversation. Teammate public replies go back by email in the same thread, and public replies
written on widget/in-app conversations continue by email when the visitor has left. Quotes,
signatures, bounces, automatic replies, and replies to Greetwell's own teammate notification
emails are handled safely without loops or silent data loss.

## Out of scope

- Newsletters and bulk campaigns.
- Custom sending-domain DKIM/SPF DNS management (tracked in E2, `#24`).

## Maintainer decisions & security invariants

All six points raised by `thomasmeadows` in `#8229748083` and `#8240974053` are binding:

1. **Always write through `internal/conversations` (`start`, `talk.add`, `talk.store`).**
   Inbound customer emails never insert directly into `conversations` or `conversation_parts`.
   They call exported helpers in `internal/conversations` (`StartEmail` and `AppendEmail`)
   which execute `start`, `open`, `talk.add`, `talk.reopened`, `talk.handOver`, and
   `talk.store` in the same transaction. V7 response-target clocks (`t.follow`) and N1
   teammate notifications (`t.tell`) therefore fire automatically.
2. **Replies to Greetwell's own N1 notification emails never become conversations.**
   Teammate notification emails (`internal/notifications/email.go`) carry
   `Auto-Submitted: auto-generated` and a `Message-ID` shaped `<notification-<id>@<host>>`.
   Inbound messages carrying `In-Reply-To`/`References` pointing to a Greetwell notification
   `Message-ID` (or addressed to the no-reply notification sender) are suppressed and recorded
   as `notification_reply`.
3. **No sender+subject fallback.**
   Because a sender header is easy to forge, matching by sender email plus subject would let a
   stranger inject messages into a customer's conversation. Without matching RFC 5322 threading
   headers (`In-Reply-To`/`References`) OR a valid signed reply-to address, Greetwell always
   starts a new conversation.
4. **Verify sender participation even when headers or reply addresses match.**
   A `Message-ID` or reply-to address can leak when an email is forwarded. Even when
   `In-Reply-To`, `References`, or a signed reply-to address identifies an existing
   conversation, Greetwell checks that the normalized `From` address belongs to a contact in
   `conversation_contacts` for that conversation. If the sender is a stranger (not a
   participant), Greetwell starts a new conversation instead of appending.
5. **Signed reply-to address with >= 128-bit HMAC within RFC 5321's 64-octet local-part.**
   Format: `reply+<base36(conversation_id)>-<base32_nopad(hmac_sha256[:16])>@<domain>`.
   - 128-bit (16-byte) HMAC-SHA256 keyed by a 32-byte per-mailbox random secret over
     `v1:<mailbox_id>:<conversation_id>`.
   - Lowercase unpadded RFC 4648 base32 produces 26 ASCII alphanumeric characters and survives
     mail relays that fold local-parts to lowercase.
   - Maximum local-part length: `6 ("reply+") + 13 (max base36 int64) + 1 ("-") + 26 = 46`
     octets, strictly within RFC 5321's 64-octet limit.
   - Verified in constant time with `hmac.Equal`.
6. **Record every ignored email with its reason for administrators.**
   Real customer mail can occasionally carry `Precedence` or `Auto-Submitted`. Rather than
   dropping suppressed mail silently, every ignored inbound message is persisted in
   `ignored_emails` with `mailbox_id`, `message_id`, `from_address`, `to_address`, `subject`,
   `reason`, `detail`, and `created_at`, and shown to administrators in the Email settings UI
   (`GET /api/greetwell/1/mailboxes/ignored`).
7. **Private notes never reach customers.**
   - Outbound enqueueing runs only for `p.public && p.kind != "note" && p.author.kind == "admin"`.
   - The outbound worker reads message bodies and attachments exclusively from the PostgreSQL
     views `customer_parts` and `customer_files` (never `conversation_parts` or
     `conversation_files`), guaranteeing defense-in-depth at both Go and SQL levels.

## Data model (`0015_mailbox.sql`)

Numbered `0015` (leaving `0014` reserved for R1 `#63`):

- `mailboxes`: configured support addresses (`name`, lowercase unique `address`, optional
  `reply_domain`, 32-byte `reply_secret`, SHA-256 `ingest_secret_hash`, `enabled`,
  `is_default`, `handoff_delay_seconds`). Secrets are never returned after one-time creation
  or rotation.
- `email_messages`: inbound and outbound message records (`mailbox_id`, `conversation_id`,
  `part_id`, `direction`, normalized `message_id` unique per mailbox for retry deduplication,
  `in_reply_to`, `references_ids`, `from_address`, `to_addresses`, `subject`, sanitized
  `quoted_html`).
- `email_outbox`: transactional delivery queue (`mailbox_id`, `conversation_id`, `part_id`
  unique, `to_address`, `subject`, `kind` in `('reply', 'handoff')`, `send_at`, `sent_at`,
  `cancelled_at`, `attempts`, `last_error`).
- `ignored_emails`: admin-visible audit log of suppressed inbound mail (`reason` in
  `'auto_submitted'`, `'precedence'`, `'bounce'`, `'notification_reply'`, `'self_sender'`,
  `'blocked_contact'`, `'empty_body'`, `'parse_error'`). Deleting a contact also purges all
  email data belonging to them (`email_messages`, `email_outbox`, and `ignored_emails`) even in
  conversations shared with other contacts, via `forget_contact_email`.
- `conversations.mailbox_id`: nullable foreign key referencing `mailboxes(id) ON DELETE SET NULL`
  linking email-originated conversations to their mailbox. Widget handoff deliveries leave
  `mailbox_id` untouched so later widget replies continue to respect the handoff delay unless
  the customer replies by email.
- `greetwell delete-contacts -restored` calls `mailbox.DropOutbox` alongside
  `notifications.Drop` so restoring a backup never re-sends historical outbound replies.

## Inbound processing pipeline

1. **Authentication & size limit:** `POST /api/greetwell/1/mailboxes/{id}/inbound` requires
   constant-time `Authorization: Bearer <token>` verified against `ingest_secret_hash` and
   caps raw message size at 25 MiB (`413` if exceeded). Accepts `message/rfc822` or JSON
   `{"raw": "..."}`.
2. **MIME & header parsing:** Strict limits (25 MiB raw, max 8 multipart nesting levels, max 50
   parts). Decodes RFC 2047 headers and `quoted-printable`/`base64` transfer encodings.
3. **Deduplication:** If `(mailbox_id, message_id)` already exists in `email_messages`, return
   `status: "duplicate"` without creating duplicate parts.
4. **Loop, bounce & N1-reply suppression:** Classify `notification_reply`, `self_sender`,
   `bounce` (RFC 3464/6522 `multipart/report; report-type=delivery-status`, `Return-Path: <>`,
   `MAILER-DAEMON` DSN), `auto_submitted` (RFC 3834 `Auto-Submitted != no`), and `precedence`
   (`bulk|junk|auto_reply|auto-reply`). `X-Auto-Response-Suppress` and `Precedence: list` alone
   are NOT suppressed because the former only requests no auto-reply and group support aliases
   commonly add `Precedence: list`. Unparseable messages (such as >50 MIME parts) are recorded
   as `parse_error`. Any match writes an `ignored_emails` row and stops without creating a
   conversation or sending any auto-reply.
5. **Untrusted content cleaning:**
   - Extract reply text/HTML, strip common email signatures (`-- `, mobile footers) and quoted
     reply chains (`On ... wrote:`, `-----Original Message-----`, `> ` blocks, `gmail_quote`),
     sanitizing both reply and collapsible quote through `internal/richtext.Clean`.
   - Route attachments through `internal/files.New` (enforcing `files.Most`, `files.Largest`,
     `files.LargestTogether`, content-type detection, and bidi/control filename cleaning).
   - If both body and attachments are empty, record `ignored_emails` (`empty_body`).
6. **Contact resolution & strict 2-tier threading:**
   - Find existing contact by lowercase email (preferring `user` over `lead`, matching
     `internal/conversations`), or create a new `lead` contact with the sender's email and
     cleaned display name. Blocked contacts are recorded in `ignored_emails` (`blocked_contact`).
   - Check Tier 1 (signed reply-to address) then Tier 2 (`In-Reply-To`/`References` against
     `email_messages`). In BOTH tiers, verify the sender's contact ID is in
     `conversation_contacts` for that conversation; if not, start a new conversation.
   - Persist via `conversations.StartEmail` or `conversations.AppendEmail` and insert the
     `email_messages` record in the same transaction.

## Outbound delivery & widget-to-email handoff

- When a teammate writes a public reply (`p.public && p.kind != "note" && p.author.kind == "admin"`),
  `conversations.Service` invokes `OnPublicReply(ctx, tx, conversationID, partID)`.
- If the conversation has an associated enabled mailbox (email thread), enqueue an `email_outbox`
  row with `kind = 'reply'` and `send_at = now()`.
- Otherwise (widget/in-app conversation), if an enabled default mailbox exists and the primary
  contact has an email address, enqueue `kind = 'handoff'` with
  `send_at = now() + handoff_delay_seconds`. If the customer replies or interacts in the
  conversation before `send_at`, cancel pending handoff rows for that conversation so active
  widget visitors are not emailed redundantly.
- `mailbox.Worker` claims due outbox rows (`FOR UPDATE SKIP LOCKED`), loads the body from
  `customer_parts` and files from `customer_files` (never `conversation_parts`), composes an
  RFC 5322 email with `Reply-To` (128-bit signed reply address), `Message-ID`, `In-Reply-To`,
  and `References` (and NO `Auto-Submitted` header), delivers through `mail.Sender.SendRaw`,
  and records the outbound `email_messages` row for future threading.

## API & Admin UI

- Admin-only (`/api/greetwell/1/mailboxes`, `/api/greetwell/1/mailboxes/{id}`,
  `/api/greetwell/1/mailboxes/{id}/rotate-token`, `/api/greetwell/1/mailboxes/ignored`)
  enforcing `auth.Service.RequireAdministrator` (`401` anonymous, `403` non-admin).
- Inbound delivery (`POST /api/greetwell/1/mailboxes/{id}/inbound`) enforcing per-mailbox
  Bearer token authentication.
- Dedicated admin-only **Email** page (`/app/email`, `EmailPage.vue` + `MailboxForm.vue`) with
  **Mailboxes** and **Ignored emails** tabs, full keyboard navigation, ARIA labels, one-time
  token display, ignored-emails audit list with reason filter, dark mode, RTL (`he`), and
  translations across all five locales (`en`, `de`, `fr`, `pt-BR`, `he`).
