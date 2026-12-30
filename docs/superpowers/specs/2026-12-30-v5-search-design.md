# V5: Conversation search, design

- **Issue:** [#14](https://github.com/occupysaas/greetwell/issues/14)
- **Status:** Approved by the maintainer on 2026-12-30, with the three proposals below.
- **Source:** Our own page and our own API. The compatible `POST /conversations/search` exists since V1 and stays as it is.

## Goal

"Someone asked about this last spring." A teammate types a few words and finds the conversation in seconds, among years
of them. Nobody finds, counts or guesses a conversation that they may not see.

## Is PostgreSQL enough?

Yes. Measured with a million made-up messages in 200,000 conversations, on PostgreSQL 18:

| Way | Slowest search | Verdict |
|---|---|---|
| Search each message, and combine the words | over 3 seconds | Too slow with common words |
| One row per conversation, any part of a word | over 1.5 seconds | Too slow with common words |
| **One row per conversation, beginnings of words, in two steps** | **about 0.3 seconds, most under 0.05** | Proposed |

The two steps: take up to 5,000 matches from the index. If that is all of them, sort them. If there are more, the words are
common, and going through the conversations from the newest finds 50 at once.

All data fitted in memory. A small server will be slower.

Measured again after building it, through the server and with the rows of the inbox, by `scripts/measure-search.sh`: every
search answered within 0.7 seconds, most within 0.3. Someone who sees only 40 of the 200,000 conversations waited at most
0.25 seconds. The words took 289 MB and their index 93 MB, next to 595 MB of messages, which are stored twice, with and
without tags. An update fills the lists on one connection. That takes about 5 minutes for a million
messages, once (worked out from 70 seconds with four connections).

## Decided by the maintainer

1. **What does a word match?** Proposed: beginnings of words. "refu" finds "refund", but "fund" doesn't. Capitals and
   accents don't matter. All words must be in the conversation, not necessarily in one message. The cost: no word forms
   ("paid" doesn't find "pay"), because that needs to know the language, and one inbox has several.
2. **Are private notes searched too?** Proposed: yes. Colleagues write there what a case was really about. Everyone who
   sees a conversation in the app sees its notes already, and a result from a note is marked as one.
3. **In which order?** Proposed: the newest message first, as in the inbox. An order by "best match" is hard to explain,
   and PostgreSQL would have to look at every match, which is slow with common words.

## Approaches

- **PostgreSQL's own index, one row per conversation (proposed).** Nothing more to install, back up or keep in step.
- A search server beside it, such as OpenSearch or Meilisearch. It forgives typing mistakes, but it is one more program to
  run, holds a second copy of private messages, and has to follow every change of access and every deletion.

## What is searched

1. Messages and notes, the title and subject, names of attached files, and names and email addresses of the customers in it.
2. A number, such as an order number, is a word too. An email address is found by each of its parts.
3. What was redacted or deleted is gone from the search in the same moment, as part of the same change.
4. A new message can be found as soon as it is saved. If a customer's name changes, their conversations follow.

## In the app

5. The inbox gets a search field above the list. The key `/` goes to it.
6. While there are words in it, the list shows results from **all** states, people and teams, with the state in each row. One
   can narrow them by state, person, team, and from which day to which day the last message was.
7. Each result shows the newest message that has one of the words, with the words marked. It says if that is a note.
8. Opening a result goes to that message, if it is among the 500 newest that the page loads.
9. The search is in the address, so going back or sending a link to a colleague works. They see only what they may.
10. Results come 50 at a time. There is no total, because counting would take longer than searching.

## Interfaces

`GET /api/greetwell/1/conversation-search` with `q`, `state`, `assignee`, `team`, `from`, `to` and `cursor`. It answers with
rows like those of the inbox, and for each the message that was found: its id, whether it is a note, and its text in
pieces that are marked or not. The pieces are plain text, so nothing that a customer wrote can become part of the page.

At most 200 characters and 10 words. A search ends after 5 seconds with a message to use more or rarer words.

## Storage

A new migration, with the next free number when it merges.

- `conversation_words`: for each conversation the list of its words, without their places. The migration fills it for existing conversations.
- PostgreSQL's extension `unaccent`, which comes with it, like `pg_trgm` that we use already.
- **PostgreSQL refuses a word list over 1 MB, and then the message couldn't be saved.** So a conversation's list stops
  growing before that. This takes tens of thousands of different words.
- `internal/search` reads the words and builds the query. Access comes from `ConversationsSQL`, as everywhere.

## Out of scope

- Search by meaning (the brief), forgiving typing mistakes, text inside attached files.
- Tags and attributes: C2 can add filters. Saving a search as a view.
- Making the compatible search faster.

## Tests

- **Access:** each kind of role, for the list, the shown text and the next page. A word in a hidden conversation gives the same
  answer as one that is nowhere.
- **Words:** beginnings, capitals, accents, Hebrew, numbers, email addresses, two words in two messages, and signs such as
  `&`, `!`, `'` and `%`, which must not become part of the query.
- **Changes:** a new message, redacting, deleting, a new name, a merged contact, and a conversation with over 1 MB of words.
- **Paging** neither skips nor repeats, on both sides of the 5,000.
- **In the browser:** keyboard only, a message that tries to run a script, desktop and phone, light and dark, Hebrew.
- **Speed:** a script to run by hand fills a database with a million messages. It isn't part of the required tests.

## Known limits

- Languages written without spaces, such as Chinese and Japanese, are found only from the beginning of a sentence or part.
- In a conversation that reached the limit, new words in later messages aren't found.
