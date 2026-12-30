# S3: Discuss a conversation in Whisperwell

Issue: [#35](https://github.com/occupysaas/greetwell/issues/35)

- **Area:** Suite
- **Size:** Medium
- **Needs:** [V3](v3-shared-inbox.md), [P2](p2-webhooks.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Send a conversation to a channel and bring the team's answer back as a private note.

## Out of scope

- Answering customers from chat.

## Code areas

- `internal/whisperwell`

## Decisions needed

- Whether it works with stock Zulip first.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-s3-whisperwell-chat-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-s3-whisperwell-chat.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `s3-whisperwell-chat`. The pull request says `Closes #35`.
