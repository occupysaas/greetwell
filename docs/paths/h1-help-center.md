# H1: Help center

Issue: [#25](https://github.com/occupysaas/greetwell/issues/25)

- **Area:** Help center
- **Size:** Large
- **Needs:** [A1](a1-roles-access.md)
- **For 0.1.0:** yes
- **Unblocks:** [H2](h2-articles-from-sophidora.md), [H3](h3-help-languages.md), [Y1](y1-ai-answers.md), [I1](i1-import-intercom.md), [P1](p1-client-checks.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Write, order and publish articles on a public site that search engines can read, on the compatible API.
- Search it from the widget.

## Out of scope

- Several languages.

## Code areas

- `internal/articles`
- `web/src/help`

## Decisions needed

- Whether Sophidora's editor is used for writing.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-h1-help-center-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-h1-help-center.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `h1-help-center`. The pull request says `Closes #25`.
