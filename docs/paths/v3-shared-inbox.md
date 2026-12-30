# V3: Shared inbox

Issue: [#12](https://github.com/occupysaas/greetwell/issues/12)

- **Area:** Conversations
- **Size:** Large
- **Needs:** [V2](v2-teams-assignment.md), [F2](f2-interviews.md)
- **For 0.1.0:** yes
- **Unblocks:** [V4](v4-saved-replies.md), [Y2](y2-ai-assist.md), [R2](r2-satisfaction.md), [S1](s1-gidora-issues.md), [S3](s3-whisperwell-chat.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Inboxes for me, my teams, unassigned and saved views, with live updates.
- Show when a colleague is reading or replying, so that nobody answers twice.
- Everything works by keyboard.

## Out of scope

- Phone app.

## Code areas

- `web/src/inbox`

## Decisions needed

- The default views and sort order.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-v3-shared-inbox-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-v3-shared-inbox.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `v3-shared-inbox`. The pull request says `Closes #12`.
