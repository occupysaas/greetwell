# R1: Reports, design

- **Issue:** [#31](https://github.com/occupysaas/greetwell/issues/31)
- **Status:** Approved by the maintainer on 2026-12-30, with the three proposals below.
- **Source:** Our own page and our own API. `statistics` in the compatible API follows Intercom's description 2.14 at
  `5b91090`, which says for each field what it counts. Checking a period and its days comes from Gidora's
  `internal/reports`; NOTICE will record the commit.

## Goal

Someone who leads a support team sees in a minute: how much comes in, how long customers wait, and who has too much to do.
Every number says how it is counted, and leads to the conversations behind it.

## What there is now

Every message, assignment and closing is kept with its time. V7 keeps office hours for each team, and whether each target was met.
`statistics` in the compatible API is empty.

## Decisions for the maintainer

1. **How do hours outside office time count?** (The brief's question.) Proposed: they don't, and the full time stands
   beside it: "First reply: 1 h 10 min in office hours, 9 h 40 min in all." The first is fair to the team, the second is what
   the customer felt. If no office hours are set, there is only one number.
   The cost: two numbers need a sentence of explanation.
2. **Who sees numbers about single teammates?** Proposed: administrators, and roles with a new permission, "See numbers
   of each teammate", which is off at first. Everyone else sees the totals and their own row. In some countries, numbers that
   compare employees need an agreement with them first. The cost: a team lead who isn't an administrator needs the permission.
3. **What happens to the numbers when conversations are deleted?** Proposed: they go too. Reports are always counted from the
   conversations that are there, so nothing about a deleted customer stays, and every number can be checked. The cost: someone who
   has closed conversations deleted after 90 days can't compare with last year. The page says so, and they can export the numbers before.

## Approaches

- **Count from the conversations when someone opens the page (proposed).** It is always right, follows the access rule,
  and also covers what was there before R1 and what an import (I1) brings.
- Add up each day in a table of its own. It is faster for very many conversations, but a total can't follow who may see what,
  and a median can't be made from the medians of days.
- Another program for reports. One more copy of customers' messages to protect.

## The page

1. "Reports" in the navigation, for everyone who sees conversations. At the top: the period (the last 7, 30 or 90 days, or two dates, at
   most 400 days) and the team. Both are in the address, so a link shows the same.
2. Each number stands beside that of the period before, of the same length. It isn't colored as good or bad: more
   conversations can be either.
3. Days are those of the reader's time zone, which the page names.
4. **"How is this counted?"** opens under each part and says it in plain words, with the rules below.
5. A chart has a table with the same numbers for those who can't see it, and doesn't rely on color.

### Volume

| Number | What it counts |
|---|---|
| New | Conversations that began in the period, split into those from customers and those from the team |
| Closed | How often a conversation was closed. One that was closed twice counts twice |
| Opened again | How often a closed one was opened again, by a message or by a teammate |
| Open now | Open and snoozed ones at this moment, whatever the period is |

A chart shows new and closed ones for each day, or for each week if the period is longer than 60 days.

### First reply

6. It counts the conversations that a customer began in the period, from their first message to the first message from a teammate.
   Notes and automatic messages are no reply.
7. The **median** is the main number: half of the customers waited less. Beside it is the time within which nine of ten had a
   reply. There is no average, because one forgotten conversation would change it a lot.
8. Conversations **without a reply yet** are counted beside it, and those that were closed without one. Otherwise the number would look
   best for a team that doesn't answer at all.
9. If the team has a target (V7), it says how many were in time, for first and later replies.

### Time to close

10. For each closing in the period: from the customer's first message since the conversation began or was closed before, until
    it was closed. Median and nine of ten, as above. The time that the team waited for the customer counts, and the page says so.
    V7's target for closing leaves this time out, so the two differ.

### Workload

11. One row for each teammate, and one for each team: open, snoozed and waiting for a reply **now**; and in the period: replies sent,
    conversations replied to, and closed. It can be sorted by each. It has no score and no ranking.
12. Someone who may see only their own numbers gets their own row and the totals.

## How it counts

13. Office hours are those that V7 kept with the conversation at that time. Where there are none, such as in older conversations,
    those that the team has today count.
14. A conversation counts for the team that it has today, also if it had another before. Replies and closings count for whoever wrote
    or closed.
15. Messages that a program added with an older date count on that date.
16. Notes, redacted texts and conversations with several customers count like others. Nothing on the page has text from a conversation.

## Who sees what

17. Every number asks the access rule of A1: it counts the conversations that the reader could open. For someone who doesn't see
    all, the page says "Of the conversations that you can see".
18. Choosing a team doesn't show more than that. Teammates without the permission can't find others' numbers through the filter,
    the export or the API either.
19. The number of new, closed and open ones, and of those without a reply, lead to the list of these conversations.

## Export

20. CSV, in UTF-8, made for spreadsheets in the reader's language: **the numbers for each day**, or **one row for each conversation**: its id,
    when it began, team, teammate, first reply and closing times in minutes, in office hours and in all, and whether each target was met.
21. No names, addresses or texts of customers are in it. The teammate is only in it with the permission from decision 2.
22. Names of teams and teammates can't run as formulas in a spreadsheet.

## Compatible API

23. `statistics` in a conversation is filled in, as the description says. It is in seconds, and most of the times
    leave out what is outside office hours.
24. `adjusted_handling_time` stays null: it needs to know when a teammate is really working, and Greetwell doesn't watch that.
25. Searching by `statistics` stays refused, with a clear message.
26. Only teammates' programs get it. Nothing made for customers has it.

## Our own API

Under `/api/greetwell/1`:

| Operation | What it does |
|---|---|
| `GET /reports` | All numbers for a period, a team and a time zone, and those of the period before |
| `GET /reports/conversations` | The conversations behind one number, in pages |
| `GET /reports/export` | The two CSV files |

## Storage

No table for numbers. A new migration has the indexes that it needs (messages by date, and by teammate and date) and the new
permission. `internal/reports` counts. The office hours come from `internal/sla`.

## Out of scope

- One's own reports, sent by email or saved, and dashboards.
- Ratings (R2), tags and attributes (C2), tickets (V6), articles (H1). Each brings its own numbers.
- The busiest hours of the week, working time, and any score for teammates.
- Excel files and PDF.

## Tests

- **Numbers:** a set of made-up conversations small enough to count by hand: nights, a holiday, a clock change, two
  closings, no reply, a reply only by note, a conversation that the team began, a message with an older date, and moving between teams.
- **Edges of a period:** a message one second before and after midnight, in a time zone with half hours, and no conversations at all.
- **Access:** the same report for an administrator, someone with a team, someone with only their own, and someone who sees none. Numbers, lists,
  export and the filter. Nobody gets numbers of single teammates without the permission.
- **Each number that leads to a list** gives as many conversations as it says, except where one can count twice.
- **Privacy:** no names or texts of customers in the export, and no `statistics` in anything made for customers.
- **`statistics`:** each field against its sentence in the description.
- **In the browser:** with the keyboard, on desktop and phone, in light and dark, and in Hebrew, with numbers and charts from right to left.
- By hand, not in CI: how long the page takes with 200,000 conversations. If it is more than about two seconds, the plan says what to change.

## Known limits

- Moving a conversation to another team moves its numbers, also those of last month.
- Numbers of past months change when conversations or customers are deleted.
- What a teammate did before their account was deleted counts, but without a name. Deactivated accounts keep theirs.
