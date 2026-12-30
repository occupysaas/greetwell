# Greetwell roadmap

This page splits Greetwell into items that several people and their agents can build at once. Each has a one-page brief here and an issue labelled `path`. The design behind it is [the roadmap design](../superpowers/specs/2026-12-29-greetwell-roadmap-design.md).

**Only the "Needs" column decides the order.** An item can be claimed when everything it needs has merged. GitHub shows the same on each issue as "Blocked by".

## Free now

F1, F3, F4, F5, C1, V1, A1, V2 and V3 are done. That frees:

- [C2](c2-attributes-tags-segments.md) Attributes, tags and segments
- [A2](a2-privacy-log.md) Log, export and deletion
- [V4](v4-saved-replies.md) Saved replies and mentions
- [V5](v5-search.md) Conversation search
- [E1](e1-email-channel.md) Answer by email
- [H1](h1-help-center.md) Help center
- [N1](n1-notifications.md) Notifications
- [W1](w1-widget-shell.md) Widget for websites
- [L1](l1-release-pipeline.md) Release pipeline
- [S1](s1-gidora-issues.md) Turn a conversation into a Gidora issue

The live status is always the issue list:

```bash
gh issue list -R occupysaas/greetwell --label path --state open --limit 100
```

## Items

### Foundation

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [F1 Source policy and project rules](f1-source-policy.md) (maintainer-only) | Small | nothing | yes | [#1](https://github.com/occupysaas/greetwell/issues/1) |
| [F3 Server and app skeleton from Gidora](f3-skeleton-from-gidora.md) | Large | F1 | yes | [#3](https://github.com/occupysaas/greetwell/issues/3) |
| [F4 API contract and mock server](f4-api-contract.md) | Large | F3 | yes | [#4](https://github.com/occupysaas/greetwell/issues/4) |
| [F5 Live updates](f5-live-updates.md) | Large | F4 | yes | [#5](https://github.com/occupysaas/greetwell/issues/5) |

### People

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [C1 Contacts and companies](c1-contacts-companies.md) | Large | F4 | yes | [#6](https://github.com/occupysaas/greetwell/issues/6) |
| [C2 Attributes, tags and segments](c2-attributes-tags-segments.md) | Medium | C1, A1, V1 | yes | [#7](https://github.com/occupysaas/greetwell/issues/7) |

### Access and privacy

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [A1 Roles and access](a1-roles-access.md) | Large | C1 | yes | [#8](https://github.com/occupysaas/greetwell/issues/8) |
| [A2 Log, export and deletion](a2-privacy-log.md) | Medium | A1, V1 | yes | [#9](https://github.com/occupysaas/greetwell/issues/9) |

### Conversations

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [V1 Conversations](v1-conversations.md) | Large | C1, F5 | yes | [#10](https://github.com/occupysaas/greetwell/issues/10) |
| [V2 Teams and assignment](v2-teams-assignment.md) | Medium | V1, A1 | yes | [#11](https://github.com/occupysaas/greetwell/issues/11) |
| [V3 Shared inbox](v3-shared-inbox.md) | Large | V2 | yes | [#12](https://github.com/occupysaas/greetwell/issues/12) |
| [V4 Saved replies and mentions](v4-saved-replies.md) | Medium | V3 | yes | [#13](https://github.com/occupysaas/greetwell/issues/13) |
| [V5 Conversation search](v5-search.md) | Medium | V1, A1 | yes | [#14](https://github.com/occupysaas/greetwell/issues/14) |
| [V6 Tickets](v6-tickets.md) | Large | V2, C2 | yes | [#15](https://github.com/occupysaas/greetwell/issues/15) |
| [V7 Office hours and response targets](v7-response-times.md) | Medium | V2, N1 | yes | [#16](https://github.com/occupysaas/greetwell/issues/16) |
| [V8 Automatic rules](v8-rules.md) | Large | V6, C2 | later | [#17](https://github.com/occupysaas/greetwell/issues/17) |

### Website widget

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [W1 Widget for websites](w1-widget-shell.md) | Large | F4 | yes | [#18](https://github.com/occupysaas/greetwell/issues/18) |
| [W2 Visitor identity](w2-visitor-identity.md) | Large | C1, W1 | yes | [#19](https://github.com/occupysaas/greetwell/issues/19) |
| [W3 Live chat in the widget](w3-widget-conversations.md) | Large | V1, W2 | yes | [#20](https://github.com/occupysaas/greetwell/issues/20) |
| [W4 Limits and spam checks](w4-widget-abuse.md) | Medium | W3 | yes | [#21](https://github.com/occupysaas/greetwell/issues/21) |
| [W5 Widget for phone apps](w5-phone-widgets.md) | Large | W3 | later | [#22](https://github.com/occupysaas/greetwell/issues/22) |

### Email

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [E1 Answer by email](e1-email-channel.md) | Large | V1 | yes | [#23](https://github.com/occupysaas/greetwell/issues/23) |
| [E2 Send from the customer's own domain](e2-sending-domains.md) | Medium | E1 | yes | [#24](https://github.com/occupysaas/greetwell/issues/24) |

### Help center

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [H1 Help center](h1-help-center.md) | Large | A1 | yes | [#25](https://github.com/occupysaas/greetwell/issues/25) |
| [H2 Publish articles from Sophidora](h2-articles-from-sophidora.md) | Medium | H1 | later | [#26](https://github.com/occupysaas/greetwell/issues/26) |
| [H3 Articles in several languages](h3-help-languages.md) | Medium | H1 | later | [#27](https://github.com/occupysaas/greetwell/issues/27) |

### AI

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [Y1 Answers from your own model](y1-ai-answers.md) | Large | H1, W3, A2 | later | [#28](https://github.com/occupysaas/greetwell/issues/28) |
| [Y2 Help for support staff](y2-ai-assist.md) | Medium | Y1, V3 | later | [#29](https://github.com/occupysaas/greetwell/issues/29) |

### Notifications and reports

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [N1 Notifications](n1-notifications.md) | Medium | V1, A1 | yes | [#30](https://github.com/occupysaas/greetwell/issues/30) |
| [R1 Reports](r1-reports.md) | Medium | V2 | yes | [#31](https://github.com/occupysaas/greetwell/issues/31) |
| [R2 Customer ratings](r2-satisfaction.md) | Small | V3, R1 | later | [#32](https://github.com/occupysaas/greetwell/issues/32) |

### Suite

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [S1 Turn a conversation into a Gidora issue](s1-gidora-issues.md) | Medium | V3 | later | [#33](https://github.com/occupysaas/greetwell/issues/33) |
| [S2 Contacts from SalesCompel](s2-salescompel-contacts.md) | Large | C2 | later | [#34](https://github.com/occupysaas/greetwell/issues/34) |
| [S3 Discuss a conversation in Whisperwell](s3-whisperwell-chat.md) | Medium | V3, P2 | later | [#35](https://github.com/occupysaas/greetwell/issues/35) |

### Moving from Intercom

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [I1 Import from an Intercom account](i1-import-intercom.md) | Large | C2, V6, H1 | yes | [#36](https://github.com/occupysaas/greetwell/issues/36) |
| [I2 Try a real move, and a guide](i2-real-import-check.md) (maintainer-only) | Medium | I1, E2, W4 | yes | [#37](https://github.com/occupysaas/greetwell/issues/37) |

### Compatible API

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [P1 Check with Intercom's own client libraries](p1-client-checks.md) | Medium | V6, H1, C2 | yes | [#38](https://github.com/occupysaas/greetwell/issues/38) |
| [P2 Webhooks](p2-webhooks.md) | Medium | V1, A1 | later | [#39](https://github.com/occupysaas/greetwell/issues/39) |
| [P3 The rest of the API](p3-rest-of-api.md) | Large | P1 | later | [#40](https://github.com/occupysaas/greetwell/issues/40) |

### Release

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [L1 Release pipeline](l1-release-pipeline.md) | Medium | F3 | yes | [#41](https://github.com/occupysaas/greetwell/issues/41) |
| [L2 Security review](l2-security-review.md) (maintainer-only) | Large | I2, P1, V4, V5, V7, R1, A2 | yes | [#42](https://github.com/occupysaas/greetwell/issues/42) |
| [L3 Release 0.1.0](l3-release-0-1-0.md) (maintainer-only) | Medium | L1, L2 | yes | [#43](https://github.com/occupysaas/greetwell/issues/43) |

## Voting

Items marked "later" have the label `roadmap-vote`. **Add a 👍 to the issue** to vote for one:
[the items, most votes first](https://github.com/occupysaas/greetwell/issues?q=is%3Aissue%20state%3Aopen%20label%3Aroadmap-vote%20sort%3Areactions-%2B1-desc).

These ideas have no brief yet, so they can be voted for but not claimed:

| Idea | Issue |
|---|---|
| Marketing campaigns and product tours | [#44](https://github.com/occupysaas/greetwell/issues/44) |
| Phone calls | [#45](https://github.com/occupysaas/greetwell/issues/45) |

- Votes help set the order after 0.1.0. They don't change what 0.1.0 has or what an item needs first.
- A vote is not a claim. To build an item that has a brief, [claim it](#claiming).

## Claiming

- **Claim:** comment `claiming` on the issue. The maintainer confirms by adding `claimed` and assigning you.
- **First comment wins** until the maintainer confirms or declines it.
- **Release:** comment `released` if you stop, and say where the work stands.
- **Finish:** the pull request says `Closes #<issue>`.

## Free items

An item is free when its issue is open, it has no `claimed` label and no waiting `claiming` comment, everything it needs has merged, and it isn't `maintainer-only` (unless you are the maintainer).

## Shared files

Two free items can still touch the same file. The ones to watch are the API contract, the database migrations, the language files and the route list.

- Change them in the smallest commit you can, and merge from `main` before opening the pull request.
- A migration takes its number when its branch merges: the next one after the latest on `main`. Never edit one that has merged.
