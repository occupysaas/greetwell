# F5: Live updates

Issue: [#5](https://github.com/occupysaas/greetwell/issues/5)

- **Area:** Foundation
- **Size:** Large
- **Needs:** [F4](f4-api-contract.md)
- **For 0.1.0:** yes
- **Unblocks:** [V1](v1-conversations.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Push new messages, typing and presence to browsers, and catch up after a lost connection without gaps or duplicates.
- Work with several servers behind a load balancer.
- A load test with thousands of open connections.

## Out of scope

- Phone notifications.

## Code areas

- `internal/live`
- `web/src/live`

## Decisions needed

- WebSocket, server-sent events or both.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-f5-live-updates-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-f5-live-updates.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `f5-live-updates`. The pull request says `Closes #5`.
