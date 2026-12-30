# I2: Try a real move, and a guide

Issue: [#37](https://github.com/occupysaas/greetwell/issues/37)

- **Area:** Moving from Intercom
- **Size:** Medium
- **Needs:** [I1](i1-import-intercom.md), [E2](e2-sending-domains.md), [W4](w4-widget-abuse.md)
- **For 0.1.0:** yes
- **Notes:** maintainer-only
- **Unblocks:** [L2](l2-security-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Move one team, with its permission, and write the guide, including changing the script on their site.

## Out of scope

- Putting real data in the repository.

## Code areas

- `docs/moving-from-intercom.md`

## Decisions needed

- What can't be moved.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-i2-real-import-check-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-i2-real-import-check.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `i2-real-import-check`. The pull request says `Closes #37`.
