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
