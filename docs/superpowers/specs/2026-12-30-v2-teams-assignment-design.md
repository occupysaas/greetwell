# V2: Teams and assignment, design

- **Issue:** [#11](https://github.com/occupysaas/greetwell/issues/11)
- **Status:** Written while the maintainer was away, after "keep going". The decisions are for the maintainer to confirm in the pull request.
- **Source:** Intercom's OpenAPI description 2.14, at the commit in `api/operations.json`.

## Goal

Conversations go to a person, to a team, or to a team that shares them out by itself. Someone who is away gets no new ones.

## Decisions

1. **A conversation can have a team and a person at once,** as in the description. Giving it to a team keeps the person only if they are in that team. Giving it to a person keeps the team.
2. A team shares out in one of three ways: by hand, in turn (`round_robin`), or by workload (`load_balanced`), where whoever has the fewest open conversations is next. By workload, a team can have a limit of open conversations for each person.
3. Only those get one who are active, not away, and whose role lets them write in conversations. A limit counts all their open conversations, also of other teams.
4. **If nobody is free, the conversation waits in the team** and goes to the first who is, oldest first. That is checked every 10 seconds. Nobody is given more than the limit.
5. **When someone goes away, their open conversations stay with them.** They know them best, and are often back soon. If they chose to hand over (`away_mode_reassign`), a conversation goes back to its team when the contact writes again, and to nobody without a team. For someone whose account was deactivated this always happens.
6. Everyone sets their own away status. For someone else's it needs an administrator. Reasons for being away get 400: they are an extra list that no item needs.
7. **Roles get one more choice: their teams' conversations.** It means their own, those of their teams, and those that have neither a team nor a person. "Own" means their own, and unassigned ones that are in none or one of their teams.
8. A conversation can't be given to someone who sees none.
9. What happens by itself is in the conversation, as done by Greetwell. It is never shown to customers.
10. Administrators manage teams. Everyone can see them. Deleting a team leaves its conversations without a team.

## Pages

"Team" gets a third tab, Teams. "Your account" gets the away status.

## Out of scope

Skills, rules that choose a team (V8), priority levels, away reasons, office hours (V7), the inbox (V3).

## Tests

- In turn, also with many at once: everyone gets the same number. By workload: the limit holds, and what waits is given out later.
- Away, deactivated, or without the right: gets none.
- Someone who sees only their teams' conversations: list, count, one.
