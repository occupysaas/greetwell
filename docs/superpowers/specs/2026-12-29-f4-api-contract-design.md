# F4: API contract and mock server

Status: draft for maintainer approval (2026-12-29). Issue: [#4](https://github.com/occupysaas/greetwell/issues/4).

## Goal

One file, `api/openapi.json`, says what the server answers. Go types, TypeScript types and a mock
server come from it. So the interface of an item can be built before or beside its server part.

## Which version: 2.14

The roadmap says 2.19, the newest. **This proposes 2.14,** because of what the clients ask for:

| Client | Version it asks for | Sign-in |
|---|---|---|
| Node 7.1.0 | 2.14 unless told otherwise | Bearer token |
| PHP 6.0.0 | 2.14 | Bearer token |
| Java 4.0.4 | 2.14 unless told otherwise | Bearer token |
| Ruby 4.2.3 | None unless told otherwise | Bearer token |
| Go, last changed in 2024 | None | Basic, and it calls `/users`, which 2.x doesn't have |

The versions contradict each other. The owner of a contact is a number in 2.14 and text in 2.19. A
ticket's assignee is the other way round. A contact's `avatar` is an object in 2.14 and text in 2.19.
One answer can't be right for both.

- **2.14 only (proposed).** Fits three clients as they come. Everything that 0.1.0 needs is in it.
- **2.19 only.** The newest, but no client asks for it by itself.
- **Both.** Two shapes for contacts, tickets and lists in every item, before anyone has asked.

P3 can add a newer version when people need one.

**The version header.** No header, or any version that the description lists, gets 2.14. Anything else
gets 400. Every answer of the compatible API says `X-Greetwell-API-Version: 2.14`, so that someone who
asked for 2.19 can see it. The known gaps list the differences.

## Approaches to the contract

- **Write it by hand.** Slower and less exact, and the source is MIT-licensed.
- **Copy the whole description.** 150 operations, of which 62 are for features we don't have.
- **Extract what we need and merge our own operations (proposed).** As in Gidora and SereneHR. The
  tools are copied from SereneHR.

A trial with the 88 operations below gave Go types that compile and TypeScript types. One Go name had
to be set by hand. It also has to turn the older way of writing "or null" (OpenAPI 3.0) into the
newer one (3.1), which SereneHR's source didn't need.

## Which operations: 88

| Item | Operations | Count |
|---|---|---|
| C1 | Contacts: list, create, show, show by external id, update, delete, merge, search, archive, unarchive, block. Their companies: list, attach, detach. Notes: list, create, show. Companies: create or update, find, show, update, delete, their contacts, list, scroll | 25 |
| C2 | Data attributes: list, create, update. Tags: list, create, show, delete. Tags of a contact: list, add, remove. Tags of a conversation: add, remove. Segments: list, show, of a contact, of a company | 16 |
| A1 | `/me`. Admins: list, show | 3 |
| V1 | Conversations: list, create, show, update, delete, search, reply, manage, add and remove a contact, redact. Send a message | 12 |
| V2 | Set someone away. Teams: list, show | 3 |
| V6 | Ticket types: list, create, show, update. Their attributes: create, update. Ticket states. Tickets: create, show, update, delete, search, reply, make from a conversation. Tags of a ticket: add, remove | 16 |
| H1 | Articles: list, create, show, update, delete, search. Collections: list, create, show, update, delete. Help centers: list, show | 13 |

Assigning is part of "manage", so V2 completes it. Saved replies, office hours, reports and
notifications have no operation in 2.14, so their items add operations of our own.

**The order changes a little.** Tags of a conversation need conversations, and tags of a ticket need
tags. So C2 also needs V1, and V6 also needs C2. The longest chain stays as long as it was.

## How it fits together

- `api/operations.json` has the commit, the file's SHA-256 and the operations by item, `planned` or
  `built`. `extract.mjs` takes them from the description: JSON only, without its descriptions and
  examples. `merge.mjs` joins them with `own.json`, which is written by hand.
- Each operation names its source in `x-source`. One that isn't built has `x-planned` with its item. A
  test fails if a route and the contract disagree.
- `NOTICE` gets Intercom's MIT notice.
- CI generates the files again, and they must not differ.

**Addresses.** The compatible API is at the root, such as `/contacts`, on the same address as the app.
Our own operations stay under `/api/greetwell/1`. The widget gets its own under `/widget` in W1,
because its visitors have no account.

**Sign-in.** A token works as Bearer, as today. The web app may use both APIs with its session.
Requests from other sites are refused in both.

**Errors.** Outside `/api/greetwell` and `/healthz`, errors have Intercom's form: `type` is
`error.list`, with a `request_id` and `errors` that have a `code` and a `message`. This includes
addresses that don't exist.

**The mock server** (`npm run dev:mock` in `web/`) knows sign-in, a few made-up contacts, companies
and conversations of a bicycle shop, with a private note. It makes up every other answer from its
schema, and refuses requests that the contract doesn't allow. It doesn't know who may see what.

## For later items

- **Admins and teams need numbers.** Conversations name their assignee by number, while our accounts
  have long ids. A1 gives each account a number, and V2 each team.
- **Avatars start as null.** For contacts and admins, the clients' own types and the 2.14 description
  disagree. P1 tries what works.
- **P1 uses Node, PHP, Java and Ruby.** The Go client can't work, and the Python one has no licence.

## Where this comes from

Intercom-OpenAPI at `5b910908fe227659f32c6c986b3944c04043e3a8`, `descriptions/2.14` and `2.19`. The
clients' versions, headers and types were read in their source on 2026-12-29. Nothing from them was
copied. [CLEAN_ROOM.md](../../../CLEAN_ROOM.md) says to run them, and doesn't mention reading.

## Checks

- Every operation is called in the mock, and its answer is compared with the contract.
- A route without an operation, or a built operation without a route, fails.
- `/contacts` still answers 404, now in Intercom's form, with the version header. An unknown version
  gets 400.
- The web app works against the mock server and the real one.

## Out of scope

Working operations of the compatible API, rate limits, and versions other than 2.14.
