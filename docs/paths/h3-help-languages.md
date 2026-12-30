# H3: Articles in several languages

Issue: [#27](https://github.com/occupysaas/greetwell/issues/27)

- **Area:** Help center
- **Size:** Medium
- **Needs:** [H1](h1-help-center.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Translations of an article, with the reader's language chosen first.

## Out of scope

- Automatic translation.

## Code areas

- `internal/articles`

## Decisions needed

- How an outdated translation is shown.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h3-help-languages-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h3-help-languages.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h3-help-languages`. The pull request says `Closes #27`.
