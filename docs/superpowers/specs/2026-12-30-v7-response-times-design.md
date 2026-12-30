# V7: Office hours and response targets, design

- **Issue:** [#16](https://github.com/occupysaas/greetwell/issues/16)
- **Status:** Approved by the maintainer on 2026-12-30, with the three proposals below.
- **Source:** Our own pages and our own API. Version 2.14 of Intercom's description has only the result, `sla_applied`
  with a name and `hit`, `missed`, `cancelled` or `active`, and says what each means. (Corrected while building: this
  spec said that the description doesn't.) How the time is counted is ours.
  Calculating with working hours comes from Servidora's `internal/sla/schedule.go`, seen at `42a6550`. NOTICE records it.

## Goal

A team promises to answer within, say, four working hours. Everyone sees which conversation is due next, and
somebody hears of it while there is still time. A night, a weekend or a holiday doesn't count against them.

## Decided by the maintainer

1. **What pauses a clock?** Proposed:

   | | First and next reply | Closing |
   |---|---|---|
   | Outside office hours, and on holidays | paused | paused |
   | We answered and wait for the customer | not running | paused |
   | Snoozed | **runs on** | paused |

   Snoozing doesn't pause a reply, because the customer still waits. Otherwise one could snooze to meet every target.
   The cost: someone who snoozes on purpose without a word misses the target.
2. **Who is warned, and when?** Proposed: once, when three quarters of the time are used up: whoever has the
   conversation, or everyone in its team if nobody has it. If it has no team either, nobody is warned, as in
   N1, but the inbox shows it. When a target is missed, the inbox shows that and nobody gets another message.
3. **What happens to running clocks when an administrator changes the hours or targets?** Proposed: they keep the old
   ones, and new clocks get the new ones. Otherwise a stricter target would turn many conversations to "missed" at once.

## Approaches

**Whose hours and targets**

- **A standard for everyone, and teams can have their own (proposed).** Small companies fill in one form. It also
  covers conversations without a team.
- Only for teams. Conversations without a team would have no target, and those are the ones that get forgotten.
- Named rules with conditions, such as "important customers". That needs attributes (C2) and rules (V8).

**Calculating**

- **Store when each clock warns and ends, and calculate again only when it stops, pauses or goes on (proposed).** The
  inbox can sort by it with an index, and nothing has to run each minute for every conversation.
- Calculate whenever something is shown. Sorting would need every open conversation's hours each time.

## Office hours and targets

1. The standard and each team can have: a time zone, hours for each weekday (several spans, such as 9–12 and 13–17),
   holidays, and up to three targets. A team without its own uses the standard, hours and targets together.
2. **Nothing is set at first,** so nothing changes until an administrator fills in the form. Without hours, every hour
   counts. Only administrators change this. Everyone can see it.
3. A holiday is a date with a name, for one year or every year.
4. Targets are in hours and minutes of office time, from 1 minute to 1,000 hours. Each can be left out. Hours in which
   a target could hardly ever be reached are refused.
5. When clocks change in spring and autumn, only the time that really passed in office hours counts.

## The clocks

| Clock | Starts | Is met by |
|---|---|---|
| First reply | The customer's first message | The first message from a teammate to the customer |
| Next reply | The customer's first message after an answer | The next message from a teammate |
| Closing | The customer's first message, or the first after closing | Closing |

6. Notes, assignments and automatic messages don't meet a reply target. More messages from the customer don't start it again.
7. In a conversation that a teammate began, the customer's first message starts "next reply" and "closing".
8. Closing without an answer ends a reply clock as cancelled: neither met nor missed.
9. If a conversation goes to a team with other hours or targets, its running clocks change to those. The time
   already used stays used.
10. A missed clock stays missed, also after an answer. A new one starts with the customer's next message.
11. Messages that a program adds with a date more than a day in the past start no clock. Nor does an import (I1).
12. Existing conversations get no clocks. They start with the customer's next message.

## In the app

13. "Team" gets a fourth tab, "Response times": the standard first, then each team, and a large dialog to change one, with
    a week that can be filled in for several days at once. It says in words what a target means, such as "a message on
    Friday at 16:00 is due on Monday at 12:00" for four hours and a day from 9 to 17.
14. A row in the inbox shows what is due next: "Reply due in 40 minutes" or "Reply was due at 14:00", in words and not
    only by color. The conversation shows all its clocks, and says if one is paused and why.
15. The inbox gets a third order, "Due first". Missed ones are at the top, and those without a clock at the end. Saved
    views can use it.
16. Notifications get a fifth kind, "A conversation is due soon", on at first, with the choices of the others.
    The rules of N1 hold: who may see it, being away, five minutes until the email, no text of a message.

## Interfaces

Our own, under `/api/greetwell/1`:

| Operation | What it does |
|---|---|
| `GET /response-times` | The standard and those of the teams |
| `PUT` and `DELETE /response-times/{team}` | Changes or removes one. `standard` is for everyone |
| `POST /response-times/example` | When a message at a given time would be due, for the form before it is saved |

`GET /inbox` gets `sort=due` and the clocks in each row. In the compatible API, conversations get `sla_applied`: its
name is the team's, or "Standard". As the description says, it is `missed` if any clock ended too late, else `hit` if any
was met, else `active` if one runs, and `cancelled` if all were. One that is overdue becomes `missed` only when a teammate
answers. (Corrected while building. The app shows it at once.) `statistics` stays empty until R1.

## Storage

A new migration, with the next free number when it merges.

- `response_times`: one row for the standard and for each team that has its own.
- `response_clocks`: conversation, which clock, start, time used, when it warns and ends, the result, and a copy of the
  hours and target that it began with. R1 can report from these rows.
- `internal/sla` calculates and doesn't know conversations. `internal/conversations` tells it what happened, in the same
  transaction. The task that wakes snoozed conversations also looks for clocks that warn or end.

## Out of scope

- Contract terms (the brief), priorities, targets by customer, rules (V8), reports (R1).
- Telling visitors when the team is back: W3 can use the hours.
- Raising the alarm with someone else when a target is missed.
- Office hours for emails and pop-ups. Being away covers that.

## Tests

- **Hours:** nights, weekends, two spans in a day, holidays, a leap day, both clock changes, and time zones with half hours.
- **Clocks:** every row of both tables, several messages, reopening, moving between teams, changing the hours meanwhile,
  a message outside office hours, deleting the team. The clock is set by the test, so nothing waits.
- **Warnings:** once with two servers, not after an answer, only to those who see the conversation, not while away.
- **Access:** only administrators change hours. The clocks of a conversation show only to those who see it.
- **Privacy:** customers get neither targets nor results from anything that is made for them.
- **In the browser:** fill in the form with the keyboard, on desktop and phone, in light and dark, and in Hebrew.

## Known limits

- Warnings and "missed" can come up to 10 seconds late, because the task runs that often.
- C2 and E1 are claimed by someone else. E1 must report its messages like the other ways to write, or they start no clock.
