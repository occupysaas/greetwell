# A2: Log, export and deletion

Issue: [#9](https://github.com/occupysaas/greetwell/issues/9)

- **Area:** Access and privacy
- **Size:** Medium
- **Needs:** [A1](a1-roles-access.md), [V1](v1-conversations.md)
- **For 0.1.0:** yes
- **Unblocks:** [Y1](y1-ai-answers.md), [L2](l2-security-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Record who exported, deleted or changed access.
- Export and delete one contact's data, files included, with backups explained.
- Rules for how long conversations are kept.

## Out of scope

- Legal advice.

## Code areas

- `internal/audit`
- `internal/retention`

## Decisions needed

- The default time to keep conversations.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-a2-privacy-log-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-a2-privacy-log.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `a2-privacy-log`. The pull request says `Closes #9`.
