# W2: Visitor identity, design

- **Issue:** [#19](https://github.com/occupysaas/greetwell/issues/19)
- **Status:** Approved by the maintainer on 2026-12-31, with 90 days.
- **Needs:** C1 (contacts) and W1 (widget), both merged. **Unblocks:** W3 (live chat).

## Goal

The server knows which contact a widget speaks for. Someone who isn't signed in is recognised when they come back in the same browser. Someone who is signed in to the customer's site is recognised everywhere, because the customer's server vouches for them. Nobody reads another person's conversations.

W2 has no chat. It builds the identity that W3 uses, and the settings for it.

## Decided by the maintainer: how long a visitor is remembered

**90 days after their last visit with the widget in use, for people who aren't signed in.** Each use starts the 90 days again. After that the conversation stays in the inbox, but that browser no longer opens it.

- 30 days is short for someone who comes back about an old question.
- A year keeps a key to a conversation in shared browsers for long, and few people come back to a support question so late.
- Safari can forget sooner: it deletes what scripts stored after seven days of use without a visit to the site.

**People who are signed in aren't remembered in the browser at all.** The customer's page vouches for them each time, so signing out there also ends it here.

## Ways to do it

| | How | For | Against |
|---|---|---|---|
| **A. A secret for visitors, a signed token for users (proposed)** | The browser keeps a random secret for a visitor who isn't signed in. The page passes a token for a user, and the server checks it with each request. | Works where browsers block third-party storage. Signing out needs nothing. The server keeps nothing for each sign-in. | The page has to renew the token when it runs out. |
| B. Exchange the token for a session | The token is used once, and then the browser keeps a session. | Short tokens, and no renewal. | The session outlives signing out unless the site ends it. On a shared computer the next person reads the conversations. |
| C. Cookies of the Greetwell server, or a frame | The server sets a cookie. | Scripts can't read it. | It is a third-party cookie. Safari blocks these, and others can. |

## People who aren't signed in

- **Nothing is stored or created until someone writes.** Opening the page or the widget makes no contact and leaves nothing in the browser. W3 asks for an identity right before it sends the first message.
- Then the server creates a contact with the role `lead` and a random secret of at least 256 bits, starting with `gwv_`. It keeps only the hash. The browser keeps the secret in `localStorage` of the customer's site.
- The secret belongs to one origin. `www.example.com` and `app.example.com` know a visitor separately.
- Scripts on the customer's page can read the secret, as they can read everything there. It opens only this visitor's own widget conversations.
- `Greetwell('shutdown')` deletes the secret in the browser and on the server.

**The secret works only while its contact is a lead.** If a teammate merges the lead into a user, or makes it a user, the secret ends. Otherwise an old browser could read what that user writes elsewhere.

**What a visitor types about themselves is never proof.** An email address is stored on their own lead, and never finds or opens an existing contact.

## People who are signed in

The customer's server signs a JSON Web Token (RFC 7519) with a secret from Greetwell. The page passes it on:

```js
window.greetwellSettings = { userJwt: async () => (await fetch('/greetwell-token')).text() }
```

`userJwt` is a token, or a function that returns one. With a function, the widget gets a new token when the old one runs out.

| Claim | Rule |
|---|---|
| `user_id` | Required. A text of 1 to 255 characters, or a whole number. It is the `external_id` of the contact, compared exactly. |
| `exp` | Required, at most 24 hours ahead. The guide recommends one hour. |
| `email`, `name` | Optional. They update the contact when they differ. |
| `iat`, `nbf` | Respected if they are there. |

- Only `HS256` is accepted, whatever the token's header says. Clocks may differ by a minute. A token has at most 8 KB. Other claims are ignored.
- `go-jose` checks the signature. We already ship it, because sign-in with an identity provider needs it.
- **The contact is created when the person first uses the widget,** not when a page loads. If there already is a contact with this `external_id`, it is used, and becomes a user if it was a lead.
- **The email in a token doesn't join it to another contact.** Not every site checks its users' addresses, so someone could sign up there with a stranger's. Teammates can still merge contacts.
- **A bad token never turns someone into an anonymous visitor.** That would split their conversations. The widget says that it can't tell who they are, and the console says why. It never shows the token.
- Without a token, plain details such as a `user_id` in the page's settings are ignored.

### When a visitor signs in

If the browser has a visitor's secret, their conversations move to the user, and the secret ends on both sides. The log gets the same entry as for a merge by a teammate, with the server as its source.

**The user doesn't get the visitor's email, phone or name.** On a shared computer they can be someone else's, and answers would then go to that address.

### Moving from Intercom

If compatibility is on, `intercom_user_jwt` in `window.intercomSettings` is read like `userJwt`. Intercom's [guide](https://www.intercom.com/help/en/articles/10589769-authenticating-users-in-the-messenger-with-json-web-tokens-jwts) says that such a token has a `user_id` and is signed with HS256, so a site has to change the secret and make sure that `exp` is there. The older `user_hash` isn't accepted: it never runs out, and Intercom itself advises against it.

## Which conversations the widget may show

**Only those that began in the widget, and that the contact is in.** This holds for users too.

Incoming email is filed under the contact that has the sender's address (E1). If a visitor typed a stranger's address, the stranger's next email would be filed under that visitor's contact. With this rule it never shows up in the widget.

- `conversations` gets the column `from_widget`. W3 sets it.
- `internal/widgetauth` has the one condition that W3 has to use for every query. It also leaves out private notes, by taking only parts that are `public`.
- The cost: people don't see their email conversations in the widget. That can come later, for addresses that are known to be theirs.

## Addresses

All are under `/widget/visitor` and take `Authorization: Bearer <secret or token>`.

| Request | What it does |
|---|---|
| `GET` | Says whether the caller is known: `anonymous` or `user`, and the name. Changes only the last use. A user who has no contact yet gets `contact: false`. |
| `POST` | Without `Authorization`: creates a visitor and returns the secret, once. With a token: creates or updates the user. `{"visitor": "<secret>"}` in the body moves that visitor's conversations. |
| `DELETE` | Forgets a visitor's secret. |

- 401 says `token_expired`, `token_invalid` or `visitor_unknown`, so that the widget knows what to do. A **blocked** contact gets 403 everywhere. What they are told is decided in W4.
- **No cookies are read or set.** These addresses are left out of the protection against requests from other sites, which would refuse them, and can be, because a browser adds nothing by itself. A teammate's session or API token gives no access here, and a visitor's gives none anywhere else.
- The allowed sites from W1 apply to all of them, also to the browser's request before the request. Other programs can pretend any origin, so this isn't what protects conversations.
- With the widget switched off, all of them answer 404.
- **Simple limits:** 30 new visitors and 100 wrong secrets or tokens from one network in 15 minutes, counted like failed sign-ins. W4 builds the full ones.

## Settings

The tab **Team → Widget** gets a section "Signed-in users", for administrators only:

- Create a secret. It is shown once, with a link to the guide.
- Up to two at a time, so that a site can change to a new one without a gap. The list shows when each was created and last used.
- Delete one, after a question that says what stops working.

Creating and deleting are in the log, without the secret. All texts are in the five languages. `docs/widget-identity.md` explains it, with examples for Node, Go, Python and PHP, and what to do if a secret leaks.

The compatible API's `/me` says `identity_verification: true` when there is a secret.

## Storage

The next free migration adds:

- `widget_secrets`: number, secret, who created it and when, last use. **The secret itself is stored,** because checking a signature needs it. Whoever can read the database can vouch for anyone, as with the reply secret of a mailbox. `docs/backup.md` says so.
- `visitor_sessions`: hash of the secret, contact, created, last use. They go with the contact. Those that are older than 90 days are deleted along the way.
- `conversations.from_widget`, false for all that exist.

An export of a contact says when their browsers were last used, but has no hashes.

Deleting a contact ends their secrets at once. **A user who is still signed in on the customer's site becomes a new, empty contact when they use the widget again.** `docs/privacy.md` says that the customer has to delete the account on their side too.

## Code

- `internal/widgetauth`: secrets, tokens, visitors, limits and the condition for conversations. `Require` gives W3 the visitor of a request.
- `internal/contacts`: finding or creating the user, and the merge, taken out of `mergeContact` so that both ways share it.
- `internal/widget`: the check of the origin, shared with the configuration.
- `widget/src/identity.ts`: storage, renewing tokens and the requests. If the browser refuses `localStorage`, the visitor is known until the page closes. The limits of W1 stay: 3 KiB and 25 KiB.
- `web/src/admin`: the section in the Widget tab.

## Tests

- **Access:** each of these gets nothing from another person: no secret, a made-up one, one that ran out, one of a deleted, merged or upgraded lead, a token with a wrong signature, `alg: none`, another algorithm, no `exp`, one that ran out or is too far ahead, a deleted secret, a teammate's session, an API token.
- **Conversations:** a stranger's email that was filed under a visitor's contact isn't shown, nor a private note, nor a conversation that began elsewhere.
- **Signing in:** conversations move, contact details don't, and the old secret no longer works. Two tabs at once make one contact.
- **Secrets:** both of two work, a deleted one stops at once, only administrators see the list, and neither the log, the list nor the server's output has one.
- **Requests:** a site that isn't allowed is refused, also before the request. A blocked contact gets 403. The limits work.
- **Widget:** nothing is stored before the first use, a token is renewed, a bad one never makes a visitor, `shutdown` forgets, and it works without `localStorage`.
- **Browser, desktop and phone:** the settings, and a page on another origin with a signed-in user.

## Not in W2

- Sending and reading messages, and a button in the widget to forget this device (W3).
- Full limits and what a blocked visitor sees (W4).
- Custom attributes and companies in a token.
- Knowing someone across several customers' sites.

## Decisions to record

79: 90 days, and nothing before the first message. 80: tokens are checked each time and not exchanged. 81: a token's email never joins contacts, and contact details don't move from a visitor to a user. 82: the widget shows only conversations that began in it.
