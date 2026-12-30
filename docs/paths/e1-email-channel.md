# E1: Answer by email

Issue: [#23](https://github.com/occupysaas/greetwell/issues/23)

- **Area:** Email
- **Size:** Large
- **Needs:** [V1](v1-conversations.md)
- **For 0.1.0:** yes
- **Unblocks:** [E2](e2-sending-domains.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Customers write to an address and it becomes a conversation. Replies go back in the same thread.
- Replies from the widget continue by email when the visitor has left.
- Handle quotes, signatures, bounces and automatic replies without loops.

## Out of scope

- Newsletters.

## Code areas

- `internal/mailbox`

## Decisions needed

- How a reply is matched when the headers are missing.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-e1-email-channel-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-e1-email-channel.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `e1-email-channel`. The pull request says `Closes #23`.
