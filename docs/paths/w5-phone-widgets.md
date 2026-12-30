# W5: Widget for phone apps

Issue: [#22](https://github.com/occupysaas/greetwell/issues/22)

- **Area:** Website widget
- **Size:** Large
- **Needs:** [W3](w3-widget-conversations.md)
- **For 0.1.0:** no

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Libraries for iOS and Android apps, with push notifications.

## Out of scope

- An app for support staff.

## Code areas

- `mobile/`

## Decisions needed

- Native code or a web view.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-w5-phone-widgets-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-w5-phone-widgets.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `w5-phone-widgets`. The pull request says `Closes #22`.
