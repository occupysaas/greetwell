# Y1: Answers from your own model

Issue: [#28](https://github.com/occupysaas/greetwell/issues/28)

- **Area:** AI
- **Size:** Large
- **Needs:** [H1](h1-help-center.md), [W3](w3-widget-conversations.md), [A2](a2-privacy-log.md)
- **For 0.1.0:** no
- **Unblocks:** [Y2](y2-ai-assist.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Answer from published articles, name the article, and hand over to a person when unsure or asked.
- The customer chooses the model and pays its provider directly, or runs one locally.
- Text from customers and articles is never treated as instructions.

## Out of scope

- Actions on a customer's account.
- A fee for each answer.

## Code areas

- `internal/ai`

## Decisions needed

- How answers are tested before they are switched on.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-y1-ai-answers-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-y1-ai-answers.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `y1-ai-answers`. The pull request says `Closes #28`.
