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
| 18 | 2026-12-30 | V1 | Whether a customer may see a part is decided when it is written. Everything for customers reads the database view `customer_parts`, and the database refuses a public note. | One place decides it for the widget, email and webhooks. [Design](../superpowers/specs/2026-12-30-v1-conversations-design.md) |
| 19 | 2026-12-30 | V1 | The text of an assignment is private. | The description doesn't say who sees it, and hiding it is the safer mistake. |
| 20 | 2026-12-30 | V1 | Messages are kept as HTML with a few tags and no attributes but the address of a link. A picture becomes a link. | Nothing from outside runs in a teammate's browser, and loading a picture would tell its sender who reads. |
| 21 | 2026-12-30 | V1 | Files are kept in PostgreSQL: at most 10 for a message, 10 MB each, 25 MB together. Their addresses need a session or token. | A backup has everything, and several servers need no shared disk. |
| 22 | 2026-12-30 | V1 | The server fetches `attachment_urls` only for pictures, and only from public addresses. | Otherwise anyone with a token could look around in the private network. |
| 23 | 2026-12-30 | V1 | A message from a teammate (`in_app`) starts a closed conversation, which opens when the contact answers. | The description starts none until then, but the message would have no place. It isn't in anyone's way. |
| 24 | 2026-12-30 | V1 | Deleting and redacting are for good, and only for administrators. | The description keeps the data for 7 days, which whoever asked for the deletion wouldn't expect. |
| 25 | 2026-12-30 | V1 | With a contact go the conversations that only they are in. In others their messages stay, without a name. | What others wrote is theirs too. Changed by 59. |
| 26 | 2026-12-30 | A1 | Administrators may do everything, and only they manage people and roles. Everyone else has one role. | Nobody can raise their own rights. [Design](../superpowers/specs/2026-12-30-a1-roles-access-design.md) |
| 27 | 2026-12-30 | A1 | Members see every conversation by default. A role can limit someone to their own and unassigned ones, or to none. | Small teams help each other, and hiding is a choice. Teams come with V2. |
| 28 | 2026-12-30 | A1 | What someone can't see doesn't exist for them: 404, and lists, searches and counts leave it out. | Otherwise a count or a search would tell that it exists. |
| 29 | 2026-12-30 | A1 | An API token has the rights of its account, read with each request. Managing people needs the web app. | A change works at once, and a leaked token can't make accounts. |
| 30 | 2026-12-30 | A1 | `GET /me` always answers `email_verified: false`. | Nobody checks a teammate's address, and the description says that programs decide about sign-ins with it. |
| 31 | 2026-12-30 | V2 | Conversations of a team go out by hand, in turn or by workload. If nobody is free they wait in the team, and nobody gets more than the limit. | Nothing is lost, and nobody is flooded. [Design](../superpowers/specs/2026-12-30-v2-teams-assignment-design.md) |
| 32 | 2026-12-30 | V2 | Open conversations stay with someone who goes away. If they chose to hand over, one goes back to its team when the contact writes again. | They know them best and are often back soon. It is what the description says about `away_mode_reassign`. |
| 33 | 2026-12-30 | V2 | When an account is deactivated, its conversations go back to their team when the contact writes again. | Otherwise the answer would reach nobody. |
| 34 | 2026-12-30 | V2 | A role can limit someone to their teams' conversations. | This completes the question that A1 left open. |
| 35 | 2026-12-30 | V2 | Reasons for being away get 400. | They need a list of their own, and no item needs one. |
| 36 | 2026-12-30 | V3 | The inbox opens with one's own open conversations, the newest message first. The other order is who has waited longest. | It is the question that the brief left open. [Design](../superpowers/specs/2026-12-30-v3-shared-inbox-design.md) |
| 37 | 2026-12-30 | V3 | Only messages and notes move a conversation in the list. `updated_at` still changes with everything. | Reading or assigning one shouldn't move it while others look at the list. |
| 38 | 2026-12-30 | V3 | The inbox marks a conversation as read, for everyone, when someone who may answer opens it. | The API has one `read` for a conversation, not one for each person. |
| 39 | 2026-12-30 | V3 | The inbox has operations of its own for lists. | The compatible lists have neither names of contacts nor the last message. |
| 40 | 2026-12-30 | V3 | The app builds messages again from the list of tags that the server lets through. | Visitors are untrusted. One mistake in the cleaner must not be enough to run something. |
| 41 | 2026-12-30 | V4 | Administrators and roles with a permission of its own change shared replies. No role has it at first. Private ones are only for their owner. | A mistake in a shared reply goes to many customers under other people's names. [Design](../superpowers/specs/2026-12-30-v4-saved-replies-design.md) |
| 42 | 2026-12-30 | V4 | Fields in saved replies are written as in version 2.19 of the description, and filled in on the server before anything is sent. A field without a value or fallback stops sending. | An import and P3 can use the same texts, and nobody gets "Hi ,". |
| 43 | 2026-12-30 | V4 | Only colleagues who see a conversation can be mentioned in it. | A mention must not give anyone access. |
| 44 | 2026-12-30 | V4 | Mentions have an operation of our own and a view in the inbox. Programs see only the text of the note. | The description has no mentions, and notifications come with N1. |
| 45 | 2026-12-30 | N1 | An email goes out only if a notification is unread after 5 minutes, and no second one about the same thing until the person has looked. | The browser is faster, and ten short messages must not become ten emails. [Design](../superpowers/specs/2026-12-30-n1-notifications-design.md) |
| 46 | 2026-12-30 | N1 | Pop-ups and emails say who and what, never what was written. | Emails pass through other companies' servers, and pop-ups show on shared screens. |
| 47 | 2026-12-30 | N1 | Messages in conversations that nobody has notify only those who switched it on. | Otherwise each new customer alerts the whole team. |
| 48 | 2026-12-30 | N1 | Pop-ups come from an open tab. There is no Web Push. | Web Push sends every message through the browser maker's servers. |
| 49 | 2026-12-30 | V7 | Snoozing pauses the target for closing, but not the one for a reply. | The customer still waits. Otherwise one could snooze to meet every target. [Design](../superpowers/specs/2026-12-30-v7-response-times-design.md) |
| 50 | 2026-12-30 | V7 | A target warns once, after three quarters of its time: whoever has the conversation, or else its team. A missed one only shows in the inbox. | There is still time to act, and nobody gets message after message. |
| 51 | 2026-12-30 | V7 | Clocks that run keep the hours and targets that they began with. Only moving to a team with others changes them. | A stricter target must not turn many conversations to "missed" at once. |
| 52 | 2026-12-30 | V7 | `sla_applied` follows the description: one that is overdue is `missed` only after the answer, and one that was met gives `hit` while others run. The app shows an overdue one at once. | Programs expect the description's meaning. People need to know now. |
| 53 | 2026-12-30 | V5 | PostgreSQL searches. Each conversation has one list of its words, which triggers keep. There is no search server. | A million messages are fast enough, and there is no second copy of private messages to protect. [Design](../superpowers/specs/2026-12-30-v5-search-design.md) |
| 54 | 2026-12-30 | V5 | A search finds beginnings of words, without capitals and accents. All words must be in the conversation. | One inbox has several languages, and word forms need to know which. |
| 55 | 2026-12-30 | V5 | Private notes are searched too, and a result from one says so. | Everyone who sees a conversation in the app sees its notes. |
| 56 | 2026-12-30 | V5 | Results are in the order of the inbox, the newest message first, without a total. | "Best match" is hard to explain, and both need every match, which is slow for common words. |
| 57 | 2026-12-30 | A2 | Conversations are kept forever until an administrator chooses a time. Then closed ones go that long after the last message, the first 24 hours after the change. | An update must not delete anything because nobody changed a setting. [Design](../superpowers/specs/2026-12-30-a2-privacy-log-design.md) |
| 58 | 2026-12-30 | A2 | An export has private notes only if someone asks for them, in a folder of their own. Otherwise it says how many are missing. | Notes may name others, and the file often goes straight to the customer. |
| 59 | 2026-12-30 | A2 | When a contact is deleted, their texts and files in conversations with others are removed too. "This text was removed" stays. This changes 25. | What someone wrote often says who they are. |
| 60 | 2026-12-30 | A2 | The log is written by the code that makes the change, in the same transaction. It has only the ids of contacts. | It can say what was meant, and a deleted contact leaves nothing else behind. |
| 61 | 2026-12-30 | A2 | Exporting needs its own permission and a role that sees all conversations. | Otherwise an export would be incomplete, or show what someone may not see. |
| 62 | 2026-12-30 | L1 | Releases are for Docker Compose, amd64 and arm64, and single programs for Linux and macOS. There is none for Windows and no Helm chart. | Each way to install has to be tried for each release. [Design](../superpowers/specs/2026-12-30-l1-release-pipeline-design.md) |
| 63 | 2026-12-30 | L1 | Backups are always encrypted, with a key that the server doesn't have. | A backup has every customer's messages, and is copied to other places. |
| 64 | 2026-12-30 | L1 | `backup.sh` keeps the ids of deleted contacts in a file, and `restore.sh` deletes them again. | A customer who was deleted must not come back, and the server's output is lost with each upgrade. |
| 65 | 2026-12-30 | R1 | Reports are counted from the conversations when someone opens the page. There is no table of numbers. What was deleted doesn't count any more. | Every number can be checked and follows the access rule, and nothing about a deleted customer stays. [Design](../superpowers/specs/2026-12-30-r1-reports-design.md) |
| 66 | 2026-12-30 | R1 | Times count only office hours, with the full time beside them. There are medians and no averages. | The first is fair to the team, the second is what the customer felt. One forgotten conversation would change an average a lot. |
| 67 | 2026-12-30 | R1 | Numbers about single teammates need a permission that no role has at first. Without it, people see the totals and their own row. | In some countries, comparing employees needs an agreement first. |
| 68 | 2026-12-30 | R1 | A conversation counts for the team that it has today. | Assignments don't always say which team one came from, and it is easier to explain. |
| 69 | 2026-12-30 | R1 | `statistics` leaves out what isn't known. `adjusted_handling_time` is null, and searching by `statistics` gets 400. | Greetwell doesn't watch when a teammate works, and the numbers are only counted for conversations that are shown. |
