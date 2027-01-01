# Greetwell

An open-source customer support product that you run yourself: a chat widget for websites, a
shared inbox, email, tickets and a help center. It is made to work with programs written for
Intercom. It is an independent clean-room project, not affiliated with Intercom, Inc.: see
[CLEAN_ROOM.md](CLEAN_ROOM.md).

> [!WARNING]
> **Not production ready.** Don't use Greetwell for real customers yet. The first preview,
> [0.1.0-rc.1](https://github.com/occupysaas/greetwell/releases/tag/v0.1.0-rc.1), is only for trying it out.

**Status:** contacts, the shared inbox, teams, search, response times, reports and the help center work. Visitors can
chat with the team, exchange files and come back to past chats. You can
[identify signed-in users](docs/widget-identity.md) and [email unseen answers](docs/email.md#website-chats).
The [roadmap](docs/paths/README.md) says what comes next, and you can
[vote for what comes after 0.1.0](https://github.com/occupysaas/greetwell/issues?q=is%3Aissue%20state%3Aopen%20label%3Aroadmap-vote%20sort%3Areactions-%2B1-desc).

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/inbox-dark.png">
  <img src="docs/images/inbox-light.png" alt="The inbox of a bike shop: views such as Mine and Unassigned with their counts, and conversations with the last message, who has them and when a reply is due">
</picture>

A conversation with a private note that only the team sees, and a customer's page:

![A conversation about missing bike lights: the customer's question, a green private note by a teammate, the reply, and the customer's thanks](docs/images/conversation.png)
![A contact with their email address, phone number, company, and a field for notes](docs/images/contact.png)

Reports, where each number says how it is counted:

![Reports of the last 30 days: how many conversations are open and waiting, how many are new, closed and opened again, each beside the period before, and a chart of new and closed conversations for each day](docs/images/reports.png)

It also works on phones, in dark colors, and in English, German, French, Portuguese and Hebrew:

<img src="docs/images/inbox-hebrew-phone.png" width="320" alt="The inbox in Hebrew on a phone, laid out from right to left">

The people in these pictures are made up.

## Try it

With Docker or Podman and Compose:

```bash
docker compose up -d --build
docker compose run --rm greetwell add-user -email you@example.com -name "Your name" -admin
```

Then open <http://127.0.0.1:8080>. If that port is taken, put `GREETWELL_PORT=8090` in front of
the first command. `docker compose run --rm greetwell help` lists the settings, including single
sign-on and email.

When someone leaves the support team, lock them out:

```bash
docker compose run --rm greetwell deactivate-user -email them@example.com
```

## Run it for real

- [Install](docs/install.md) a release, with HTTPS and email.
- [Backups](docs/backup.md): encrypted, and how to restore one.
- [Upgrade](docs/upgrade.md) to another version.
- [Tickets](docs/tickets.md) for customer requests and internal work.
- [Customers' data](docs/privacy.md): export, deletion and the log.

## Take part

To help, read [CONTRIBUTING.md](CONTRIBUTING.md). To report a security problem,
follow the [security policy](SECURITY.md).

## License

[Apache License 2.0](LICENSE).
