# P2: Webhooks

Issue: [#39](https://github.com/occupysaas/greetwell/issues/39)

- **Area:** Compatible API
- **Size:** Medium
- **Needs:** [V1](v1-conversations.md), [A1](a1-roles-access.md)
- **For 0.1.0:** no
- **Unblocks:** [S3](s3-whisperwell-chat.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Signed webhooks in the compatible format, with retries and a log.
- Block private network addresses.

## Out of scope

- An app store.

## Code areas

- `internal/webhooks`

## Decisions needed

- Which topics come first.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-p2-webhooks-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-p2-webhooks.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `p2-webhooks`. The pull request says `Closes #39`.
