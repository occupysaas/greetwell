# V1: Conversations

Issue: [#10](https://github.com/occupysaas/greetwell/issues/10)

- **Area:** Conversations
- **Size:** Large
- **Needs:** [C1](c1-contacts-companies.md), [F5](f5-live-updates.md)
- **For 0.1.0:** yes
- **Unblocks:** [A2](a2-privacy-log.md), [V2](v2-teams-assignment.md), [V5](v5-search.md), [W3](w3-widget-conversations.md), [E1](e1-email-channel.md), [N1](n1-notifications.md), [P2](p2-webhooks.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Start, reply, note, close, snooze and reopen, on the compatible API.
- Private notes that can never reach a customer, by email, widget or API.
- Files on messages.

## Out of scope

- Assignment rules.

## Code areas

- `internal/conversations`

## Decisions needed

- How message formatting is stored and cleaned.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-v1-conversations-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-v1-conversations.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `v1-conversations`. The pull request says `Closes #10`.
