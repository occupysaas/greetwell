# N1: Notifications

Issue: [#30](https://github.com/occupysaas/greetwell/issues/30)

- **Area:** Notifications and reports
- **Size:** Medium
- **Needs:** [V1](v1-conversations.md), [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [V7](v7-response-times.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Assignments, mentions and new replies in the app, in the browser and by email.

## Out of scope

- Phone notifications.

## Code areas

- `internal/notifications`

## Decisions needed

- When email is used instead of the browser.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-n1-notifications-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-n1-notifications.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `n1-notifications`. The pull request says `Closes #30`.
