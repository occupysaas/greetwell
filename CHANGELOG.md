# Changelog

What is new in each version, for the people who run Greetwell. [Upgrade](docs/upgrade.md) says how to move to one.

## Unreleased

Visitors can chat with your team from the website widget, see when someone is typing and exchange files.
They can return to past chats or forget a shared device. Administrators can [set up signed tokens](docs/widget-identity.md)
under **Team → Widget** and [send unseen answers by email](docs/email.md#website-chats).

Teammates can block new visitors from a network for 24 hours. Administrators can lift blocks
under **Team → Widget** and get alerts when unusually many chats start. The widget now
[limits daily use and reads](docs/widget-identity.md#widget-limits) and refuses program files.
Check [your proxy settings](docs/install.md) so network limits and blocking work.

If you run a reverse proxy, [turn off buffering for the live stream](docs/widget-identity.md#live-updates).
A visitor who later starts a separate email thread may appear as two contacts.

You can now [turn a conversation into a ticket](docs/tickets.md), follow a request through
to resolution and link private work to it. Customers can follow progress in chat and get
email when you need an answer or finish the work.

After upgrading, an administrator can add the first type under **Team → Tickets**.
Until then the inbox stays as it was. If you delete old conversations automatically,
a later change to a ticket starts its [retention period](docs/privacy.md#old-conversations) again.

Administrators can [check a mailbox](docs/email.md#check-a-mailbox) under **Email**.
Greetwell reads public DNS records and sends a test email to verify delivery and the signature.
A warning never stops answers from going out.

## 0.1.0-rc.1

A first preview, to try out. It isn't ready for real customers yet: there is no website widget, no answering by email and
no help center.

- **Inbox:** conversations with replies, private notes and files, teams, assignment, snoozing, saved views, saved replies,
  mentions and search.
- **Contacts and companies,** with notes, merging, and everything that a customer wrote in one place.
- **Response targets** with office hours, for each team.
- **Reports:** how much comes in, how long customers wait, and who has how many, with files for a spreadsheet.
- **Notifications** in the app and by email for your team.
- **Roles:** who sees which conversations and contacts, and who may change them. Single sign-on with OpenID Connect.
- **Privacy:** export and delete what you have about a customer, delete old conversations by themselves, and a log of who did it.
- **API:** the parts of version 2.14 of Intercom's API for contacts, companies, conversations, admins and teams.
- **Encrypted [backups](docs/backup.md).** Customers who were deleted don't come back when you restore one.
- In English, German, French, Portuguese and Hebrew, also on phones and in dark colors.
