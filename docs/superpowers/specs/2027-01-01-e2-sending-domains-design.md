# E2: Send from the customer's own domain, design

- **Issue:** [#24](https://github.com/occupysaas/greetwell/issues/24)
- **Status:** Draft. The maintainer chose way B and "warn, never block" on 2027-01-01.
- **Needs:** E1, merged. Built on V6 (#15), whose pull request is open. **Unblocks:** I2.

## Goal

Answers leave from the team's own support address. If its domain doesn't allow that, they land in spam, and today nobody in Greetwell finds out. An administrator should see whether a mailbox's emails can be trusted by the systems that receive them, and what to change if not.

It has failed, even if it works otherwise, if it says that all is well while answers go out unsigned, or if it stops answers that arrive today.

## Ways to build it

| | How | For | Against |
|---|---|---|---|
| A. Read the public records only | Look up SPF, DKIM, DMARC and MX | Simple, and needs no incoming mail | The records don't say which signature the mail server uses, or whether it signs at all |
| **B. Records and a test email (chosen)** | Greetwell also writes to its own reply address and checks the signature of what comes back | Checks what really goes out, and that answers find their way in | A full result needs working incoming mail |
| C. Greetwell signs by itself | The domain publishes one record | Works with any mail server | Keeps a private key, and is more than the brief asks for |

## What an administrator sees

Under **Email**, each mailbox shows one result, when it is from, and the button **Check**.

| Result | When |
|---|---|
| **Not checked yet** | Nobody has checked since the mailbox was made, or its address or reply domain changed |
| **Waiting for the test email** | It was sent less than 15 minutes ago and hasn't come back |
| **Ready** | The test email came back with a valid signature of the mailbox's own domain, and no row below is a problem |
| **Needs attention** | Something below is a problem |
| **Not fully checked** | Nothing is known to be wrong, but a lookup failed or the test email couldn't be sent |

Opening it shows a row for each thing that was checked. A row says in plain words what was found and what to do, with the record as it is now and the one to add where Greetwell can know it. Records can be copied. Technical names such as SPF are there too, because that is what the domain's provider calls them.

The page updates by itself while it waits. Everything works with a keyboard, in all five languages.

## What is checked

| Row | Fine | Advice | Problem |
|---|---|---|---|
| **Test email** | It came back | | It didn't within 15 minutes, or the mail server refused it. Its answer is shown |
| **Signature (DKIM)** | Valid, and from the mailbox's domain | | None, not valid, or only from another domain |
| **Who may send (SPF)** | One record | None | More than one, or one that lets anyone send |
| **Rule for fakes (DMARC)** | One record | None. The record to start with is `v=DMARC1; p=none` at `_dmarc.` and the domain | More than one |
| **Receiving (MX)** | The reply domain has one | None, but it has an address, which mail servers also accept | Neither, or it says that it takes no mail |

- **Advice doesn't keep a mailbox from being Ready.** A valid signature of the own domain is enough for DMARC.
- "From the mailbox's domain" means the same organizational domain, or exactly the same if the DMARC record says `adkim=s`. If the mailbox's own domain has no DMARC record, the one of its organizational domain counts.
- If DMARC tells others to quarantine or refuse, and the signature doesn't fit, the row says that answers will probably be refused or go to spam.
- **Greetwell never says that SPF allows the mail server.** It knows where it hands emails over, not from which addresses they go on. The row says so and points to the mail provider's guide.
- **A missing signature can be a false alarm:** a mail server may not sign what it delivers to itself. The row says so, and how to make sure: send an answer to an address elsewhere.
- **A lookup that fails is never a problem of the domain.** The row says that it couldn't be checked. A domain or record that doesn't exist is an answer, not a failure.

## The test email

- It goes the way of an answer: through the same mail server, from the mailbox's address, to `reply+check-` and a random code at the reply domain. The guide's mail setup already lets addresses with `reply+` in.
- It holds no customer data, only a sentence on what it is, and it is marked as automatic.
- Only the newest code of a mailbox counts, once, for 24 hours. The database keeps its hash. A late email still replaces "didn't come back".
- When it arrives with the mailbox's token, Greetwell recognizes the code before anything else. It makes no conversation, no contact and no line under **Ignored emails**. A wrong, used or old code is treated as any other email, so the rule for the own address ignores it.
- The signature is checked on the bytes as they arrived, outside the database transaction. At most 5 signatures are looked at, and all lookups together may take 10 seconds.
- Without a mail server in the settings, or while the mailbox is disabled, only the records are checked, and the row says why.

## Before a mailbox is ready

**Nothing is blocked.** Email goes out as today, whatever the result is. Blocking would stop working installations after an upgrade, and a failed lookup would stop answers. A mailbox that needs attention says so on the Email page only.

Nothing is checked by itself. A new mailbox can't pass yet, because its token has to reach the mail server first. After it is saved, the page says that checking is the next step once incoming mail is set up.

## Safety

- Only administrators see results and start checks, as with everything about mailboxes. Others get 403. It is not open to API tokens where the other operations for mailboxes aren't.
- One check a minute for each mailbox. Earlier ones get 429.
- Records and answers of mail servers are text from strangers: they are shown as text, cut to 500 characters, and never decide anything but the result.
- Greetwell looks up names only for the mailbox's domains and for the signatures in its own test email. It opens no connection to what it finds.

## Parts

- **`internal/mailbox`:** the check, the recognition of the test email before `Ingest` stores anything, and the routes. The records and the verdict are a part of their own, which gets its lookups from outside, so that tests need no network.
- **Database:** one migration, `0023`, with one row for each mailbox: the last check. It goes when the mailbox goes, or when its address or reply domain changes.
- **API:** the list of mailboxes also has the last check. `POST /api/greetwell/1/mailboxes/{id}/check` starts one. The server sends codes and values, and the app has the sentences.
- **New dependency:** `github.com/emersion/go-msgauth` 0.7.3 (MIT), only its DKIM part. Organizational domains come from `golang.org/x/net/publicsuffix`, which is in a module that we have.
- **Sources:** RFC 6376 and 8463 (DKIM), 7208 (SPF), 7489 (DMARC), 5321 and 7505 (MX).

## Tests

- Each row in each state, with made-up records, also for a domain such as `example.co.uk`, and a lookup that fails or takes too long.
- A test email through the test SMTP server and back: signed, changed on the way, signed by another domain, unsigned, with six signatures, late, twice, with an old code, and at another mailbox.
- None of these makes a conversation, a contact, a notification or a line under Ignored emails.
- An answer still goes out while the mailbox needs attention.
- Someone who isn't an administrator can neither read nor start a check.
- The page by keyboard, in English and Hebrew, at 320 pixels.

## Documents

`docs/email.md` gets a section on checking a mailbox and on each result. Decisions: warn and never block, the test email instead of asking for a selector, and what counts as Ready.

## Left out

- Signing by Greetwell, and keeping keys.
- Checking again by itself, and telling someone when a record breaks later. The page shows how old a result is.
- The address for notifications and invitations (`GREETWELL_SMTP_FROM`). Only mailboxes are checked.
- Lists of blocked senders, and whether a provider such as Gmail puts an answer into spam. Nobody can promise that.
- Following SPF's includes.
