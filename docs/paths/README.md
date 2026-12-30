# Greetwell roadmap

This page splits Greetwell into items that several people and their agents can build at once. Each has a one-page brief here and an issue labelled `path`. The design behind it is [the roadmap design](../superpowers/specs/2026-12-29-greetwell-roadmap-design.md).

**Only the "Needs" column decides the order.** An item can be claimed when everything it needs has merged. GitHub shows the same on each issue as "Blocked by".

## Free on day one

- [F1](f1-source-policy.md) Source policy and project rules (maintainer-only)
- [F2](f2-interviews.md) Talk to support teams (maintainer-only)

Merging F1 frees [F3](f3-skeleton-from-gidora.md) (Server and app skeleton from Gidora).

The live status is always the issue list:

```bash
gh issue list -R occupysaas/greetwell --label path --state open --limit 100
```

## Items

### Foundation

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [F1 Source policy and project rules](f1-source-policy.md) (maintainer-only) | Small | nothing | yes | {{issue:F1}} |
| [F2 Talk to support teams](f2-interviews.md) (maintainer-only) | Small | nothing | yes | {{issue:F2}} |
| [F3 Server and app skeleton from Gidora](f3-skeleton-from-gidora.md) | Large | F1 | yes | {{issue:F3}} |
| [F4 API contract and mock server](f4-api-contract.md) | Large | F3 | yes | {{issue:F4}} |
| [F5 Live updates](f5-live-updates.md) | Large | F4 | yes | {{issue:F5}} |

### People

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [C1 Contacts and companies](c1-contacts-companies.md) | Large | F4 | yes | {{issue:C1}} |
| [C2 Attributes, tags and segments](c2-attributes-tags-segments.md) | Medium | C1, A1 | yes | {{issue:C2}} |

### Access and privacy

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [A1 Roles and access](a1-roles-access.md) | Large | C1 | yes | {{issue:A1}} |
| [A2 Log, export and deletion](a2-privacy-log.md) | Medium | A1, V1 | yes | {{issue:A2}} |

### Conversations

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [V1 Conversations](v1-conversations.md) | Large | C1, F5 | yes | {{issue:V1}} |
| [V2 Teams and assignment](v2-teams-assignment.md) | Medium | V1, A1 | yes | {{issue:V2}} |
| [V3 Shared inbox](v3-shared-inbox.md) | Large | V2, F2 | yes | {{issue:V3}} |
| [V4 Saved replies and mentions](v4-saved-replies.md) | Medium | V3 | yes | {{issue:V4}} |
| [V5 Conversation search](v5-search.md) | Medium | V1, A1 | yes | {{issue:V5}} |
| [V6 Tickets](v6-tickets.md) | Large | V2 | yes | {{issue:V6}} |
| [V7 Office hours and response targets](v7-response-times.md) | Medium | V2, N1 | yes | {{issue:V7}} |
| [V8 Automatic rules](v8-rules.md) | Large | V6, C2 | later | {{issue:V8}} |

### Website widget

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [W1 Widget for websites](w1-widget-shell.md) | Large | F4 | yes | {{issue:W1}} |
| [W2 Visitor identity](w2-visitor-identity.md) | Large | C1, W1 | yes | {{issue:W2}} |
| [W3 Live chat in the widget](w3-widget-conversations.md) | Large | V1, W2 | yes | {{issue:W3}} |
| [W4 Limits and spam checks](w4-widget-abuse.md) | Medium | W3 | yes | {{issue:W4}} |
| [W5 Widget for phone apps](w5-phone-widgets.md) | Large | W3 | later | {{issue:W5}} |

### Email

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [E1 Answer by email](e1-email-channel.md) | Large | V1 | yes | {{issue:E1}} |
| [E2 Send from the customer's own domain](e2-sending-domains.md) | Medium | E1 | yes | {{issue:E2}} |

### Help center

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [H1 Help center](h1-help-center.md) | Large | A1 | yes | {{issue:H1}} |
| [H2 Publish articles from Sophidora](h2-articles-from-sophidora.md) | Medium | H1 | later | {{issue:H2}} |
| [H3 Articles in several languages](h3-help-languages.md) | Medium | H1 | later | {{issue:H3}} |

### AI

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [Y1 Answers from your own model](y1-ai-answers.md) | Large | H1, W3, A2 | later | {{issue:Y1}} |
| [Y2 Help for support staff](y2-ai-assist.md) | Medium | Y1, V3 | later | {{issue:Y2}} |

### Notifications and reports

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [N1 Notifications](n1-notifications.md) | Medium | V1, A1 | yes | {{issue:N1}} |
| [R1 Reports](r1-reports.md) | Medium | V2 | yes | {{issue:R1}} |
| [R2 Customer ratings](r2-satisfaction.md) | Small | V3, R1 | later | {{issue:R2}} |

### Suite

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [S1 Turn a conversation into a Gidora issue](s1-gidora-issues.md) | Medium | V3 | later | {{issue:S1}} |
| [S2 Contacts from SalesCompel](s2-salescompel-contacts.md) | Large | C2 | later | {{issue:S2}} |
| [S3 Discuss a conversation in Whisperwell](s3-whisperwell-chat.md) | Medium | V3, P2 | later | {{issue:S3}} |

### Moving from Intercom

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [I1 Import from an Intercom account](i1-import-intercom.md) | Large | C2, V6, H1 | yes | {{issue:I1}} |
| [I2 Try a real move, and a guide](i2-real-import-check.md) (maintainer-only) | Medium | I1, E2, W4 | yes | {{issue:I2}} |

### Compatible API

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [P1 Check with Intercom's own client libraries](p1-client-checks.md) | Medium | V6, H1, C2 | yes | {{issue:P1}} |
| [P2 Webhooks](p2-webhooks.md) | Medium | V1, A1 | later | {{issue:P2}} |
| [P3 The rest of the API](p3-rest-of-api.md) | Large | P1 | later | {{issue:P3}} |

### Release

| Item | Size | Needs | 0.1.0 | Issue |
|---|---|---|---|---|
| [L1 Release pipeline](l1-release-pipeline.md) | Medium | F3 | yes | {{issue:L1}} |
| [L2 Security review](l2-security-review.md) (maintainer-only) | Large | I2, P1, V4, V5, V7, R1, A2 | yes | {{issue:L2}} |
| [L3 Release 0.1.0](l3-release-0-1-0.md) (maintainer-only) | Medium | L1, L2 | yes | {{issue:L3}} |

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
