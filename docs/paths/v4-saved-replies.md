# V4: Saved replies and mentions

Issue: [#13](https://github.com/occupysaas/greetwell/issues/13)

- **Area:** Conversations
- **Size:** Medium
- **Needs:** [V3](v3-shared-inbox.md)
- **For 0.1.0:** yes
- **Unblocks:** [L2](l2-security-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Saved replies with fields filled in from the contact, private or shared.
- Mention a colleague in a note.

## Out of scope

- Automatic actions.

## Code areas

- `internal/replies`
- `web/src/inbox`

## Decisions needed

- Who may edit shared replies.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-v4-saved-replies-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-v4-saved-replies.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `v4-saved-replies`. The pull request says `Closes #13`.
