# H2: Publish articles from Sophidora

Issue: [#26](https://github.com/occupysaas/greetwell/issues/26)

- **Area:** Help center
- **Size:** Medium
- **Needs:** [H1](h1-help-center.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Choose Sophidora pages to publish, and keep them up to date.
- A page that isn't marked for publishing can never appear.

## Out of scope

- Editing in both places.

## Code areas

- `internal/sophidora`

## Decisions needed

- What happens when a published page is restricted later.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h2-articles-from-sophidora-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h2-articles-from-sophidora.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h2-articles-from-sophidora`. The pull request says `Closes #26`.
