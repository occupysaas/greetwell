# E2: Send from the customer's own domain

Issue: [#24](https://github.com/occupysaas/greetwell/issues/24)

- **Area:** Email
- **Size:** Medium
- **Needs:** [E1](e1-email-channel.md)
- **For 0.1.0:** yes
- **Unblocks:** [I2](i2-real-import-check.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Check the records that a domain needs, and explain in plain words what is wrong.

## Out of scope

- Running a mail server.

## Code areas

- `internal/mailbox`
- `web/src/admin`

## Decisions needed

- What is allowed before a domain passes.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-e2-sending-domains-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-e2-sending-domains.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `e2-sending-domains`. The pull request says `Closes #24`.
