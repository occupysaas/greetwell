# Answer by email

This guide shows one complete way to receive customer emails in Greetwell and send teammate
replies back out in the same thread, using [Postfix](https://www.postfix.org/). Any mail
server or inbound webhook relay that can POST the raw RFC 5322 message works the same way.

## How it works

1. Outbound replies and widget-to-email handoffs go through your SMTP server (`GREETWELL_SMTP_*`).
2. Each outbound customer email sets a signed `Reply-To` address in the form:

   ```text
   reply+<conversation>-<signature>@<reply_domain>
   ```

   The `<signature>` is a 128-bit HMAC keyed to the mailbox, and the `+` sub-address lets your
   mail server deliver every `reply+…` address to one handler without creating per-conversation
   aliases.
3. Your mail server delivers incoming RFC 5322 messages for both the support address (for
   example `support@example.com`) and `reply+…@<reply_domain>` to Greetwell's inbound endpoint:

   ```text
   POST https://support.example.com/api/greetwell/1/mailboxes/<id>/inbound
   Authorization: Bearer <ingest_token>
   Content-Type: message/rfc822
   ```

## Website chats

With SMTP and an enabled default mailbox, visitors can leave an address while writing if the team
is away, or after their first message otherwise. Signed-in users get answers at the address their
site supplies. In a chat with several contacts, only the last customer to write gets the answer.
If that contact has no address, Greetwell doesn't pick another recipient.

Greetwell waits for the mailbox's handoff delay before emailing a chat answer. Seeing it in an open
chat in a visible tab cancels pending emails through that answer for that contact. Writing alone
doesn't cancel them. Mail already on its way can still arrive. Adding an address later includes
unseen answers. Changing it redirects pending answers.

**A typed address can receive answers and ticket notices.** Anyone can type someone else's address. It never opens
old chats. New mail and API lookups by address skip contacts whose address was only typed.
A person who chats and then sends a separate email can therefore have two contacts. Teammates
can find both in the app. Once a teammate changes the address, the visitor can't edit it.

A reply to a chat email stays in that conversation. The inbox shows the full thread and where the
next answer will go. While the customer's latest message came by email, teammates' answers go
by email immediately. The widget shows **Answered by email** for both sides of that exchange and
hides their text and files permanently. Writing in the widget again brings future answers back to
the chat. If the destination changes while you write, check it before sending again.

## Ticket emails

For a [Customer ticket](tickets.md), choosing **Waiting on customer** or **Resolved**
queues a notice with the type and the name of the state for customers. Keep personal
details out of both names. The title, fields and private notes stay with the team.
Starting a ticket alone sends no email. Before the first customer message, answers
and notices go to the contact you chose.

A chat notice waits for the mailbox's handoff delay. An email notice waits one minute.
If an answer goes out to the same contact and address through the same mailbox and
channel while the notice waits, one email carries the answer, its files and the state.

Seeing the change in chat or changing state again before sending cancels the pending
notice. A new state never cancels the answer. Mail already on its way can still arrive.
Adding an address later doesn't send old state changes. Blocked contacts and addresses
that have bounced permanently get neither answers nor notices.

## 1. Set up outbound SMTP

Add your SMTP settings to `.env` beside `compose.yaml` (see `greetwell help` for OAuth and
TLS options):

```bash
GREETWELL_URL=https://support.example.com
GREETWELL_SMTP_ADDR=smtp.example.com:587
GREETWELL_SMTP_FROM="Support <noreply@example.com>"
GREETWELL_SMTP_USERNAME=smtp-user
GREETWELL_SMTP_PASSWORD=smtp-password
```

Restart Greetwell and confirm SMTP works:

```bash
docker compose up -d --no-build
docker compose run --rm greetwell test-email -to you@example.com
```

Without SMTP configured, Greetwell does not queue outbound replies in `email_outbox`.

## 2. Add a mailbox in Greetwell

1. Sign in as an administrator and open **Email** (`/app/email`).
2. Click **Add a mailbox**.
3. Enter:
   - **Name:** `Support`
   - **Email address:** `support@example.com`
   - **Reply domain:** `mail.example.com` (optional; leave blank to use `example.com`)
   - **Offline handoff delay (seconds):** `120`
   - Tick **Enabled** and **Default mailbox for offline handoff** if you also want chat widget
     conversations handed off by email when a visitor leaves.
4. Click **Save**. Copy the one-time **inbound token** (`gw_in_…`) and the **inbound endpoint**
   path (`/api/greetwell/1/mailboxes/<id>/inbound`).

## 3. Point DNS for inbound mail

Add an `MX` record for your reply domain (or support domain) pointing to the host running
Postfix. For example, use this record for `mail.example.com`.

```text
mail.example.com.   IN MX 10 mx.example.com.
```

If `support@example.com` is on a separate corporate mail system (such as Google Workspace or
Microsoft 365), either forward `support@example.com` to `support@mail.example.com` or set up
a routing rule that delivers a copy to Postfix.

Follow your mail provider's instructions to set up SPF and DKIM for your sending domain.
After step 5, [check the mailbox](#check-a-mailbox).

## 4. Pipe mail from Postfix to `/inbound`

### Save the mailbox token

Create a user for the script, and a file with the token that only this user can read:

```bash
useradd --system --no-create-home --shell /usr/sbin/nologin greetwell-mail
install -d -m 750 -o root -g greetwell-mail /etc/greetwell
cat <<'EOF' > /etc/greetwell/inbound-1.env
GREETWELL_INBOUND_URL=https://support.example.com/api/greetwell/1/mailboxes/1/inbound
GREETWELL_INGEST_TOKEN=gw_in_replace_with_your_token
EOF
chown root:greetwell-mail /etc/greetwell/inbound-1.env
chmod 640 /etc/greetwell/inbound-1.env
```

### Install the delivery script

Create `/usr/local/bin/greetwell-inbound` (`chmod 755`):

```bash
#!/usr/bin/env bash
set -euo pipefail
# Usage: greetwell-inbound /etc/greetwell/inbound-1.env
source "$1"

http_code=$(curl -sS --max-time 30 \
  -o /dev/null \
  -w '%{http_code}' \
  -X POST \
  -H "Authorization: Bearer ${GREETWELL_INGEST_TOKEN}" \
  -H "Content-Type: message/rfc822" \
  --data-binary @- \
  "${GREETWELL_INBOUND_URL}") || exit 75

# 2xx: delivered (created, replied, duplicate, checked, or ignored).
# 400 and 413: this email is empty or too large, so the sender gets it back.
# Anything else, such as a wrong token or a disabled mailbox, can be put right: exit 75
# (EX_TEMPFAIL) makes Postfix keep the email and try again, for 5 days unless you change it.
case "$http_code" in
  2*)      exit 0 ;;
  400|413) exit 69 ;;
  *)       exit 75 ;;
esac
```

### Configure Postfix for `support@…` and `reply+…`

In `/etc/postfix/main.cf`, enable `+` sub-addressing so every `reply+<conversation>-<sig>@mail.example.com`
address matches `reply@mail.example.com`. The `D` flag below needs one recipient at a time:

```text
recipient_delimiter = +
relay_domains = mail.example.com
relay_recipient_maps = hash:/etc/postfix/transport
transport_maps = hash:/etc/postfix/transport
greetwell_destination_recipient_limit = 1
message_size_limit = 26214400
```

Only the addresses in the transport map are accepted then. If the `MX` record of `example.com`
itself points to this server, add `example.com` to `relay_domains` as well. Then all its other
addresses are refused, so only do that when it has none.

In `/etc/postfix/transport`, route the support address, the address that it is forwarded to, and
`reply@mail.example.com` to the `greetwell` pipe transport:

```text
support@example.com       greetwell:
support@mail.example.com  greetwell:
reply@mail.example.com    greetwell:
```

Compile the map:

```bash
postmap /etc/postfix/transport
```

In `/etc/postfix/master.cf`, add the `greetwell` pipe transport (the `D` flag adds
`Delivered-To`, preserving the exact `reply+…` address even if a forwarding rule rewrote `To:`):

```text
greetwell unix - n n - - pipe
  flags=DRhu user=greetwell-mail argv=/usr/local/bin/greetwell-inbound /etc/greetwell/inbound-1.env
```

Reload Postfix:

```bash
systemctl reload postfix
```

## 5. Check the full round trip

1. Send an email from a personal account to `support@example.com`.
2. Confirm a new conversation appears in Greetwell's inbox.
3. Reply to the conversation as a teammate and check that your personal account receives the
   email with `Reply-To: reply+<id>-<signature>@mail.example.com`.
4. Reply to that email from your personal account and confirm the answer threads into the same
   conversation.
5. If an expected message does not appear in the inbox, check **Email → Ignored emails** as an
   administrator to see whether it was filtered (for example as `auto_submitted`, `bounce`, or
   `parse_error`) and why. A recognized test email returns `checked` and appears
   only in the mailbox check.

## Check a mailbox

After the round trip, open **Email** as an administrator. Choose **Check** beside the
mailbox, then **Details**. The page shows when the check started. No result stops
answers from going out.

Greetwell looks up public DNS records. It also sends a test email from the mailbox's
address through the same mail server as your answers. It contains no customer data.
It goes to an address like `reply+check-<code>@mail.example.com`.

Your bridge must pass the full recipient address to Greetwell with the mailbox's token.
Keep it in `To`, `Cc`, `Delivered-To`, `X-Original-To` or `Envelope-To`. The Postfix
setup above adds `Delivered-To`. Without the address, Greetwell can't recognize the
test email. A recognized test email creates no conversation. It must come from the
mailbox or carry `Auto-Submitted: auto-generated`. A changed or ambiguous sender
makes the signature invalid. The check accepts at most 256 KiB including up to
64 KiB of headers. Other mail follows the ordinary delivery rules, including
letters with expired or used codes. **Ignored emails** hides codes in addresses
such as `reply+check-[redacted]@mail.example.com`.

You can start one check per minute per mailbox. Only the newest code works, once,
for 24 hours from the start of the check. A new check replaces the previous result.
Changing the mailbox address or reply domain clears it.

| Result | What to do |
|---|---|
| **Not checked yet** | Set up incoming mail, then choose **Check**. |
| **Waiting for the test email** | Leave the page open to see updates. After 15 minutes without a reply, the result changes to **Needs attention**. Check the route back to Greetwell. A late arrival can still update the result while the code works. |
| **Ready** | The email came back with a valid signature for your domain. All lookups finished without a problem. Read any advice and check again after changes. |
| **Needs attention** | Open **Details**. Fix any problems below and check again. A known problem takes priority even if other checks are still running. |
| **Not fully checked** | Wait for pending lookups. Try again if a lookup failed or the mail server was busy or unreachable. If the mailbox is disabled or SMTP isn't set up, only the records are checked. Enable the mailbox and set up SMTP to test delivery. |

### Read the details

- **Test email**. If the server refused the email, read its reply and check that it
  accepts the mailbox's sender address. If the email never came back, check the
  `reply+` route, recipient address and token in step 4.
- **Signature (DKIM)**. A mail server signs a message with a private key. Recipients
  use the domain's public key to check the signature. Greetwell checks up to five
  signatures. One valid match is enough. For example, `send.example.com` and
  `support.example.com` share the same organizational domain, `example.com`.
  With `adkim=s` in DMARC, the signing domain must match the sender's domain exactly.
  Ask your mail provider to sign for your domain if only another domain signed.
  If the signature is invalid, look for changes after signing, such as an added footer.
  Some servers skip signing local mail. If there's no signature, send an answer to
  an account elsewhere and check the signature there.
- **Who may send (SPF)**. This DNS record lists who may send mail for a domain.
  Use your mail provider's instructions to publish one SPF record. Combine duplicates
  and remove any rule that lets everyone send (`all` or `+all`). Greetwell can't
  see which server finally delivers your mail. It doesn't follow `include` rules
  or confirm that SPF allows that server.
- **Rule for fakes (DMARC)**. This tells recipients what to do when neither SPF
  nor DKIM confirms the domain in the From address. Greetwell looks for a policy at the
  organizational domain if the sender's domain has no record. Keep just one record at each name.
  If none applies, start with a TXT record of `v=DMARC1; p=none` at
  `_dmarc.example.com` for `example.com`. This asks for no special action on failure.
  With `p=quarantine` or `p=reject`, a missing or mismatched signature could send
  answers to spam or cause recipients to refuse them.
- **Receiving replies (MX)**. This record names a server that takes mail for the
  reply domain. The number before the name gives its priority. Lower numbers come
  first. Without MX, senders can try the domain's IP address. Add an MX record as
  in step 3 if neither exists. If the domain says it takes no mail (`0 .`),
  replace that record with the mail server's MX record. Remove `0 .` even if
  another MX record already names the server.

You can still see **Ready** if SPF or DMARC is missing or the reply domain has
only an IP address. A failed lookup leaves a question open. It doesn't mean
a record is missing. Even **Ready** can't promise an answer will reach someone's inbox.
The check covers this mailbox only. It doesn't test the address for invitations or
notifications.
