# N1: Notifications, design

- **Issue:** [#30](https://github.com/occupysaas/greetwell/issues/30)
- **Status:** Approved by the maintainer on 2026-12-30, with the three proposals below.
- **Source:** Our own pages and our own API. Version 2.14 of Intercom's description has no notifications.
  The list, the email queue and the retries follow Gidora's `internal/notifications` at `8df7ac78`. NOTICE
  records what is copied.

## Goal

A teammate hears within seconds that a customer answered, that they got a conversation or that a colleague needs
them, without watching the inbox. If they aren't at the computer, one email tells them. Nobody gets ten emails
because a customer sent ten short messages.

## Decided by the maintainer

1. **When is email used instead of the browser?** Proposed: the browser at once, and an email only if the
   notification is still unread after 5 minutes. After that, no second email about the same thing until they have
   looked.
2. **Do pop-ups and emails show what was written?** Proposed: no. They say who and what, such as "Rosa Almeida
   answered", with a link. Emails pass through other companies' servers and pop-ups show on shared screens, and
   what customers and notes say is private. The cost is one more click.
3. **Who hears about a message in a conversation that nobody has?** Proposed: only those who switch it on for
   themselves. On for everyone, each new customer would alert the whole team. The cost: until someone switches it
   on, a new conversation that isn't given to anyone shows only in the inbox.

## Approaches

**Reaching the browser**

- **Pop-ups from an open Greetwell tab (proposed).** It uses the live connection that we have (F5) and no other
  service. With no tab open there is no pop-up, and the email comes instead.
- Web Push. It also works with every tab closed, but messages go through Google's, Mozilla's or Apple's servers,
  and it needs a service worker, keys and a list of devices. Gidora has the code, so it can follow as an item of its own.

**Deciding who gets an email**

- **Wait 5 minutes, then check whether it was read (proposed).** One rule, and easy to explain.
- Send at once if the person has no page open. An open page doesn't mean that someone sits in front of it.
- A daily summary. Too late for a customer who waits.

**Creating notifications**

- **In the code that writes a message, assignment or mention, in the same transaction (proposed).** Both are saved
  or neither, and an import (I1) can leave them out.
- A trigger in the database. It can't tell an import from a customer, nor who did it.

## What one is notified about

| Kind | When | At first |
|---|---|---|
| Assignment | A conversation was given to me, by a colleague, a program or the team's distribution | on |
| Mention | A colleague mentioned me in a note | on |
| Message | A customer wrote in a conversation that I have | on |
| Unassigned | A customer wrote in a conversation that nobody has, in one of my teams or in no team | off |

1. Nobody is notified about what they did themselves, such as taking a conversation.
2. Only active people who can see the conversation are notified. This is checked when it happens, whenever the list
   is shown, and again just before an email goes out.
3. For each conversation and kind there is at most one unread notification. If the customer writes again, it moves
   to the top and counts the messages.
4. If one message gives a person two kinds, such as a first message that is distributed to them, they get only the
   assignment.
5. Messages that a program adds with a date more than a day in the past notify nobody.

## In the app

6. A bell in the header, for those who may see conversations, with the number of unread notifications ("99+" above
   99). The tab's title has the number too.
7. The bell leads to a "Notifications" page with the tabs Unread and All, a pager, and "Mark all as read". A row
   says who, what and when, and opens the conversation.
8. Opening a conversation, or answering in it, marks its notifications as read, for that person only. One can also
   be marked as read or unread in the list.
9. Notifications are deleted after 90 days.

## In the browser

10. Pop-ups are off until someone presses "Turn on in this browser" on the Account page. Only then does the browser ask
    for permission. If it was refused there, the page explains that it can only be changed in the browser's settings.
11. A pop-up shows only while no Greetwell tab is visible, and once, however many tabs are open. A click opens the
    conversation. After a lost connection, old news doesn't pop up all at once: more than three become one pop-up
    with their number.
12. Browsers allow pop-ups only over HTTPS and on the same computer, and phone browsers not in this way. The button
    isn't shown there, and a text says why.

## By email

13. Emails need the mail settings that exist already (`GREETWELL_SMTP_…`). Without them, the Account page says that this
    server sends no email, and nothing waits to be sent.
14. An email goes out when a notification has been unread for 5 minutes. Everything that is due for one person by
    then goes into one email, with a link for each conversation, up to 20, and the number of the others.
15. Just before sending, it is checked again: still unread, still visible to them, still theirs for a message or
    assignment, still nobody's for the kind "Unassigned". If not, it is left out.
16. If the mail server fails, it is tried again with growing pauses, for a day at most. With several servers, each
    email is sent by only one. If the connection breaks after the message was handed over, it isn't sent again.
17. Emails are in the language that the person last chose in the app, or English. So the app saves this choice in the account.
18. The email links to the settings. It says that answers to it reach nobody, since it isn't a message to the customer.

## Settings

19. On the Account page, for each kind: "List, browser and email", "List only" or "Off". Below that is one switch for all
    emails, and the button for pop-ups in this browser.
20. **While someone is away** (V2), they get neither pop-ups nor emails. The list still fills up. Once they are back,
    what arrived meanwhile isn't sent afterwards.

## Our API

All under `/api/greetwell/1`, only for one's own notifications.

| Operation | What it does |
|---|---|
| `GET /notifications` | A page of the list, newest first, with `unread` and `cursor` |
| `GET /notifications/count` | How many are unread, up to 100 |
| `PUT /notifications/{id}` | Marks one as read or unread |
| `POST /notifications/read` | Marks all as read, up to the newest one that the page showed |
| `GET` and `PUT /notification-settings` | The choices, the switch for emails, the language, and whether this server sends email |
| `PUT /inbox/{id}/seen` | Replaces `mentions-seen` from V4: clears one's mentions and notifications in this conversation |

The live stream gets the kind `notification`. Unlike the others, it goes only to the person whom it is about.

## Storage

A new migration, with the next free number when it merges.

- `notifications`: person, conversation, kind, the newest message or note, how many, when, when read, when to send the
  email and how often that was tried. Deleting a conversation or redacting a note removes what belongs to it.
- `notification_settings`: only choices that differ from the usual ones.
- `users`: language, and whether to send emails.

Existing mentions and assignments don't become notifications.

## Out of scope

- Phone notifications, Web Push, sounds, Slack and other services.
- Quiet hours, daily summaries, choices for each team, following a conversation that isn't mine.
- That a snoozed conversation opened again. The brief doesn't name it. V7 adds its own kind for response targets.
- Emails to customers (E1).

## Tests

- **Access:** each kind for someone who can't see the conversation, for every kind of role. Losing access removes it from
  the list and the number, and stops an email that waits. Nobody can read or mark someone else's.
- **Privacy:** the text of a message or note is in no email, no pop-up and no live event. No email goes to a customer.
- **Who:** not oneself, not someone deactivated, automatic distribution, someone away, a first message, old dates.
- **Email:** read in time, ten messages in a row, a conversation given to someone else meanwhile, a mail server that is
  down, refuses, or breaks off, two servers at once, and each language. The clock is set by the test, so nothing waits.
- **Untrusted names:** a customer's name with HTML or line breaks, in the email and the pop-up.
- **In the browser:** the bell counts up without loading the page, a pop-up shows only for a hidden page and only once
  with two tabs, and everything works with the keyboard, on desktop and phone, in light and dark, and in Hebrew.

## Known limits

- Someone who reads the news in a pop-up and doesn't open the conversation still gets the email.
- E1 is claimed by someone else. When it makes messages from emails, it must call the same function as the other ways
  to write, and must not turn answers to notification emails into conversations.
