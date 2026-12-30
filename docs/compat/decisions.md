# Decisions

What we chose where the sources leave it open, or where the choice shapes the product. Newest last.

| # | Date | Item | Decision | Why |
|---|---|---|---|---|
| 1 | 2026-12-29 | F4 | The compatible API follows version 2.14 of Intercom's API. | Intercom's Node, PHP and Java libraries ask for it by default, and newer versions contradict it. [Design](../superpowers/specs/2026-12-29-f4-api-contract-design.md) |
| 2 | 2026-12-29 | F4 | 88 of its operations are planned for 0.1.0: those that its items need. | The rest belongs to P3 or to features we don't have. |
| 3 | 2026-12-29 | F4 | No `Intercom-Version`, or any from 1.0 to 2.19, gets 2.14. Others get 400. Every answer has `X-Greetwell-API-Version: 2.14`. | Refusing real versions would stop programs that would mostly work. The header shows which version answered. |
| 4 | 2026-12-29 | F4 | The compatible API is at the root of the site, and our own under `/api/greetwell/1`. | Intercom's libraries only let you change the address of the server. |
| 5 | 2026-12-29 | F4 | Errors without a code of their own get `parameter_invalid`, `unauthorized`, `action_forbidden`, `not_found`, `rate_limit_exceeded` or `bad_request`. A failure of the server gets `server_error`. | The description has all of them but the last, and names none for that case. |
| 6 | 2026-12-29 | F4 | Contact ids aren't treated as UUIDs, and a request may match more than one of the listed choices. | The description asks for a UUID of 24 characters, which doesn't exist, and some of its choices overlap. |
| 7 | 2026-12-30 | C1 | Contacts never merge by themselves. Only a lead merges into a user, whose own values stay. | Anyone can type someone else's address. [Design](../superpowers/specs/2026-12-30-c1-contacts-companies-design.md) |
| 8 | 2026-12-30 | C1 | `external_id` is unique. A user without one can't take the address of another user: 409. Leads may share addresses. | Otherwise a program that sends the same person twice makes two of them. |
| 9 | 2026-12-30 | C1 | Contact and company ids are 24 hexadecimal digits, chosen at random. | They have the form that programs expect, an import can keep its ids, and nobody can guess one. |
| 10 | 2026-12-30 | C1 | Custom attributes, tags and segments get 400 until C2, also in a search. | Taking them and losing them would be worse. |
| 11 | 2026-12-30 | C1 | A search compares dates by whole days in UTC, and text without looking at upper and lower case. | The description says so for dates, and says nothing about case. |
| 12 | 2026-12-30 | C1 | Notes are kept as plain text and answered as HTML with only `<p>` and `<br>`. | No HTML from outside reaches a page. |
| 13 | 2026-12-30 | C1 | Scrolling through companies has no time limit, and several programs can do it at once. | The limits in the description only protect Intercom's servers. |
| 14 | 2026-12-30 | C1 | Only administrators delete contacts and companies. Everyone who is signed in sees and edits them, until A1. | Deleting can't be undone. |
| 15 | 2026-12-30 | F5 | Open pages follow changes with server-sent events, not WebSocket. | We send little, and plain HTTP works with every proxy without a new dependency. [Design](../superpowers/specs/2026-12-30-f5-live-updates-design.md) |
| 16 | 2026-12-30 | F5 | An event only names what changed, and a page loads again after a lost connection. | Access is checked in one place, a private note can't leak here, and there is no log of events to keep. |
| 17 | 2026-12-30 | F5 | Triggers in the database announce changes. | No code can forget it, and what is rolled back is never announced. |
