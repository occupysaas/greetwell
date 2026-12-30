# Security policy

Greetwell is a customer support system. It will hold a company's conversations
with its customers, and its widget will take input from anyone on the internet.
We take vulnerability reports seriously
and are grateful for them.

## Reporting a vulnerability

**Please do not open a public issue, discussion or pull request for a security
problem.**

Email **security@occupysaas.com**, or use GitHub's
[private vulnerability reporting](https://github.com/occupysaas/greetwell/security/advisories/new)
on this repository.

Please include:

- the version or commit, and relevant configuration with secrets removed;
- the steps to reproduce, and what an attacker gains;
- whether you believe it is being exploited.

Never include:

- passwords, tokens or keys that work;
- real people's data, or records exported from a real account;
- the address or account details of a live site.

If a credential has leaked, revoke it first. If you would like to send a fix,
attach it to the private report rather than opening a public pull request.

## Supported versions

Greetwell has not published a release yet. Until it does, security fixes land on
`main`.

| Version | Security fixes |
|---|---|
| `main`, until the first release | Yes |
| The latest release, once there is one | Yes |
| Earlier releases, pre-releases and old commits | No |

## What to expect

- We aim to acknowledge your report within 3 working days.
- We aim to send an initial assessment (confirmed or not, and a severity) within
  10 working days.
- We aim to fix critical and high-severity issues within 30 days of
  confirmation, and keep you informed until then.
- We publish a GitHub security advisory with the fix and credit you, unless you
  prefer otherwise. Please keep the issue confidential until then.

This is a volunteer-maintained project before its first release, so these are
targets, not contractual guarantees.

## Scope

In scope:

- the website widget: visitor identity, reading someone else's conversation, and
  anything that harms the website it runs on;
- the server: its APIs, sign-in, roles and access, search, reports, file handling,
  notifications and webhooks;
- email in both directions, including forged senders and replies that land in the
  wrong conversation;
- importing accounts and files, including files made to attack the importer;
- the web app, the inbox and the help center, including text from a
  visitor that runs code in someone's browser;
- database migrations;
- release files and the pipeline that builds them, once releases exist.

Showing someone a conversation, contact, file or count that they aren't allowed
to see is a security problem, however small the leak. So is a private note that
reaches a customer.

Out of scope:

- vulnerabilities in third-party dependencies that Greetwell does not expose
  (report them upstream; tell us if Greetwell is affected);
- issues that need a malicious operator, or someone who already has direct
  access to the database;
- features that the [roadmap](docs/paths/README.md) lists but that aren't built;
- denial of service by sheer traffic volume. Single requests that cost far more
  to process than to send are in scope.

Greetwell is planned to start from the code of its sibling project
[Gidora](https://github.com/occupysaas/gidora). If you know that a problem
affects Gidora too, say so in the same report.

Behavior that differs from Intercom's documentation but is not a security
problem is a normal bug: please open a public issue.

Never test against Intercom's services to find or confirm a problem in
Greetwell. See [CLEAN_ROOM.md](CLEAN_ROOM.md).
