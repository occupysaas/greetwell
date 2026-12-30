# W3: Live chat in the widget

Issue: [#20](https://github.com/occupysaas/greetwell/issues/20)

- **Area:** Website widget
- **Size:** Large
- **Needs:** [V1](v1-conversations.md), [W2](w2-visitor-identity.md)
- **For 0.1.0:** yes
- **Unblocks:** [W4](w4-widget-abuse.md), [W5](w5-phone-widgets.md), [Y1](y1-ai-answers.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Send, receive, typing, files and past conversations.
- Say when the team is away and offer email instead.

## Out of scope

- Voice and video.

## Code areas

- `widget/`
- `internal/widget`

## Decisions needed

- What a visitor sees after closing the browser.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-w3-widget-conversations-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-w3-widget-conversations.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `w3-widget-conversations`. The pull request says `Closes #20`.
