# Greetwell: roadmap design

Status: draft for maintainer approval (2026-12-29).

## Intent

Greetwell is an open-source, self-hosted customer support product: a chat widget for websites, a shared inbox, email, tickets and a help center. Programs written for the Intercom API can use it.

Intercom charges for each seat, and again for each issue that its AI resolves. Greetwell charges for neither. Chatwoot already gives people an open-source choice, so Greetwell has to earn its place: the Intercom-compatible API, the links to the rest of the suite, and AI that uses the customer's own model.

## Decisions

- **Start from Gidora.** Same stack (Go, PostgreSQL, Vue, TypeScript). F3 copies it at one recorded commit.
- **Compatible from the start, from a licensed source.** Intercom publishes its API description on GitHub under the MIT licence. Version 2.19 has 291 operations. F4 takes the ones we need and keeps the notice.
- **The widget is our own.** It isn't in the API description, so its look, code and protocol are designed here.
- **Visitors are untrusted.** The widget is open to the whole internet. Identity (W2) and limits (W4) are part of 0.1.0, not extras.
- **A private note can never reach a customer.** That rule is tested for email, widget, API and webhooks.
- **AI comes after 0.1.0**, with the customer's own model and no fee for each answer.

## Release 0.1.0

30 of the 42 items make up 0.1.0. The [roadmap](../../paths/README.md) marks them.

## Not planned for 0.1.0

- AI answers and suggested replies
- Automatic rules
- Widgets inside phone apps
- Marketing campaigns and product tours
- Phone calls

## The longest chain

This order decides how soon 0.1.0 can ship, whatever the number of people:

F1 → F3 → F4 → C1 → V1 → V2 → V6 → I1 → I2 → L2 → L3

Give these items to the most available person first. Everything else can run beside them.

## Every plan keeps the same shape

1. Review Intercom's public changelog since the last plan, where the item is about compatibility.
2. Observe or read the permitted sources in `CLEAN_ROOM.md`, and record what you learned in your own words in `docs/compat/observations/`.
3. Storage, through a forward-only migration with an upgrade test.
4. API operations, with the source of each.
5. Behavior, with access checks on every read path.
6. Interface, translated and usable by keyboard.
7. Tests, including one with someone who isn't allowed.
8. Documentation, decisions and known gaps.

## Risks

- **Copied code drifts from its sibling.** A security fix in one project must reach the others. F3 records the source commit, and security fixes name the sibling repositories to check.
- **The widget is the largest attack surface in the suite.** It runs on other people's websites and takes input from anyone. W1 to W4 get the most careful review.
- **Chatwoot is ahead.** There are no support teams to ask yet, so F2 (talks with them) was dropped. If teams turn out to be happy with Chatwoot, change the plan.
- **Agents agree with each other.** The reviewer of a task is never the model that wrote it.
