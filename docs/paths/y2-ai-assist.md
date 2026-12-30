# Y2: Help for support staff

Issue: [#29](https://github.com/occupysaas/greetwell/issues/29)

- **Area:** AI
- **Size:** Medium
- **Needs:** [Y1](y1-ai-answers.md), [V3](v3-shared-inbox.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Suggest a reply and sum up a long conversation. A person always sends it.

## Out of scope

- Sending by itself.

## Code areas

- `internal/ai`
- `web/src/inbox`

## Decisions needed

- What is sent to the model.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-y2-ai-assist-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-y2-ai-assist.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `y2-ai-assist`. The pull request says `Closes #29`.
