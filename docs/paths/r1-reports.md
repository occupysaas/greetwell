# R1: Reports

Issue: [#31](https://github.com/occupysaas/greetwell/issues/31)

- **Area:** Notifications and reports
- **Size:** Medium
- **Needs:** [V2](v2-teams-assignment.md)
- **For 0.1.0:** yes
- **Unblocks:** [R2](r2-satisfaction.md), [L2](l2-security-review.md)

## Scope

If this seems to need more, raise it on the issue rather than widening the item.

- Volume, first reply time, time to close and workload, with export.
- Explain every number.

## Out of scope

- Custom report builder.

## Code areas

- `internal/reports`
- `web/src/reports`

## Decisions needed

- How hours outside office time are counted.

## How to start

1. Claim the issue (see [Claiming](README.md#claiming)).
2. Spec: run `superpowers:brainstorming` and settle the decisions above in `docs/superpowers/specs/YYYY-MM-DD-r1-reports-design.md`.
3. Plan: run `superpowers:writing-plans` on the approved spec and save `docs/superpowers/plans/YYYY-MM-DD-r1-reports.md`.
4. Build it as [Working with agents](../agents.md) describes.
5. Branch: `r1-reports`. The pull request says `Closes #31`.
