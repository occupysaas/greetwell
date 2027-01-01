# W3: Live chat in the widget, design

- **Issue:** [#20](https://github.com/occupysaas/greetwell/issues/20)
- **Status:** Approved by the maintainer on 2026-12-31. Reviewed by Codex.
- **Needs:** V1 (conversations) and W2 (visitor identity), both merged. **Unblocks:** W4, W5 and Y1.

## Goal

Someone on a customer's website writes in the widget and gets an answer there, without an account and without waiting on the page. The team answers from the inbox it already has. If nobody is there, the widget says so, and the answer can come by email.

It has failed, even if it works otherwise, if a visitor sees a private note or someone else's conversation, or if a message is lost or sent twice without anyone noticing.

## Decided by the maintainer

- **After closing the browser, visitors see their past chats,** for 90 days after they last used the widget (W2). A button lets them forget this device.
- **Answers arrive over a live stream** while the widget is open (A below).
- **Away** means outside the office hours, or everyone who can answer is away. Visitors can still write.
- **An answer that was seen in the widget isn't emailed as well.**
- **A typed address only receives answers.** It never opens older chats.
- **A closed chat opens again** when the visitor writes in it.
- W3 has basic limits. W4 builds the full protection.

## Ways to do it

| | How | For | Against |
|---|---|---|---|
| **A. A live stream (chosen)** | While the widget is open in a visible tab, one connection stays open. The server says that something changed, and the widget loads it. | Answers and typing show at once. It uses the hub of F5. | Each open widget holds a connection. |
| B. Regular checks | The widget asks every few seconds. | Simplest, and works behind any proxy. | Everything lags, and quiet chats cause requests. |
| C. WebSocket | A connection in both directions. | Nothing that a chat needs. | A second live system beside the one we have. |

## What the visitor sees

```
┌ Support ───────────── × ┐   ┌ ‹  Chat ───────────── × ┐
│ We're away. Back Monday │   │      Where's my order? ▐│
│ at 09:00.               │   │▌Sam: Let me check.      │
│ [ New message ]         │   │ Sam is typing…          │
│ Past chats              │   │ Email me the answer:    │
│ • Where's my order?  ●  │   │ [ you@example.com ] [OK]│
│ Forget this device      │   │ [ Write…        ] 📎 ➤ │
└─────────────────────────┘   └─────────────────────────┘
```

- **Start:** whether the team is away, "New message", and past chats, with a dot where an answer is unread. The order is by the last message that the visitor can see: the inbox's own times also change with private notes. Someone without past chats goes straight to writing.
- **Chat:** messages with the teammate's name and the time, files, "Chat closed" and "Message removed". Older messages load when scrolling up. Enter sends, Shift+Enter starts a new line.
- **Sending:** a message shows at once as "Sending". If it fails, it stays with "Try again". Each has an id that the widget makes up, and the server accepts an id once, so trying again never sends it twice.
- **Quick replies** that a teammate offers through the API show as buttons. Choosing one sends it. Only the newest offer that the visitor can see counts, so a hidden one never gives its text away.
- **Going to another page:** for someone who has written, the widget opens again in the same chat. The tab's `sessionStorage` keeps only the chat's id and that it was open, also for signed-in users. The id opens nothing by itself, and `shutdown` removes it. A text that wasn't sent is lost.
- **The button on the page** has a dot for an unread answer, and its label says so too.
- **A secret that no longer works:** in an open chat, the widget says that this chat isn't available on this device any more, keeps the text, and offers to start a new one. It never moves the text to a new chat by itself. For a new message it gets a new identity and tries once more, but only if this was the first try. Otherwise an earlier try may have arrived under the old identity, and the widget asks first.
- Everything works with a keyboard and a screen reader, which announces new messages once. All texts are in the five languages. Times are in the visitor's time zone.

**Forget this device** is for visitors who aren't signed in. After a question, it deletes the secret in the browser and on the server. The team keeps the conversations. Signed-in users don't get it, because nothing in their browser opens their chats.

## Which conversations and messages

Every query uses `widgetauth.Conversations` and reads two new views for visitors, of parts and of files. They are made from `customer_parts` and `customer_files`, which email also uses, and leave out what the next section hides. Someone else's conversation or file answers 404, like one that doesn't exist. A chat that starts in the widget sets `from_widget`.

**What was written by email stays in the email.** If a visitor types a stranger's address, the stranger gets the answer and may reply. Without a rule, that reply would show in the visitor's widget. So:

- A customer's message that came by email shows as "Answered by email", without text or files.
- So does a teammate's answer to it, which goes out by email at once.
- When the visitor writes in the widget again, the chat goes on there.
- A column on the part says that it belongs to the email side. It is set when the part is written, and never changes. The inbox still shows everything.
- A customer's message that a program adds through the API counts as written in the widget.

This changes E1: today, every answer in a conversation that was once continued by email is emailed at once. For one that began in the widget, what counts from now on is where the customer wrote last.

**The inbox says where an answer goes:** "Goes to the website chat" or "Goes by email". If that changes while a teammate writes, the server refuses the answer, and the inbox keeps the text and asks them to check it. Otherwise an answer meant for the email could show in the widget. Programs that use the API aren't asked.

## A typed address isn't proof

Today, email from an address is filed under the contact that has it, and the API finds contacts by address. With typed addresses, a stranger's email could land on a visitor's contact, and changing the address later would send the team's answers to someone else. So a contact's address is marked as typed when a visitor enters it:

- **New email is never filed under a contact whose address is only typed.** The sender gets a contact of their own. A reply to an email from the chat still goes to that chat.
- Finding a contact by address, in the API or to add someone to a conversation, skips these too. Teammates still see and find them in the web app.
- When a teammate sets or changes the address, it is no longer typed, and the visitor can't change it any more.

The cost is that someone who first chats and later sends an email is there twice until a teammate sorts it out.

## Live updates

- The widget reads the stream with `fetch`, because `EventSource` can't send the secret or token.
- It is open only while the widget is open and the tab is visible. Each visitor can have 5, and each network 200, counted by each server.
- **The visitor's stream only says that something public changed, and who is typing.** It never says anything about a private note, an assignment or another conversation, not even that something happened. So it needs signals of its own from the database, and can't pass on those of the inbox.
- Every 25 seconds the server checks that the identity still works and isn't blocked, and otherwise ends the stream.
- After an interruption the widget connects again, waiting longer each time, and loads what it shows. If nothing arrives within 10 seconds of connecting, as behind some proxies, it asks every 15 seconds instead.

**While the widget is closed** and the tab is visible, it asks once a minute whether there is an unread answer. It does so only for someone who has written: a visitor with a stored secret, or a signed-in user whose first check finds a chat. That first check asks the customer's page for a token once per page.

**These checks don't restart the 90 days,** and neither does the stream. Only opening the widget and using it does. Otherwise visiting the site would be enough.

## Typing

- **The visitor types:** the inbox shows it in the open conversation. Only the fact is sent, never the text.
- **A teammate types:** the widget shows "Sam is typing…", only while they write an answer to the customer. **Writing a private note shows nothing.** Presence (F5) doesn't know the difference today, so the inbox has to say which one it is. Colleagues see what they see now.
- It ends with the message, when the text is emptied, or by itself after a short time.

## When the team is away

The server works it out when the widget opens:

1. **Outside the office hours** from V7. An existing chat uses its team's hours if it has some, and a new one the standard hours. Without hours, this rule doesn't apply. The widget says when the team is back.
2. **Everyone who can answer is marked away.** In a chat that has a team, that means its members and whoever the chat is assigned to. Otherwise it means everyone who may answer conversations. Then there is no time to give, and the widget says that the answer will take longer.

Anyone can ask for this before writing. The answer has only whether the team is away, when it is back, and whether answers can come by email. It has no names and no numbers.

## Email

The widget offers email **only if it can work:** sending is set up, and there is an enabled default mailbox. It asks only visitors who aren't signed in. For users, the address comes from the site's token.

- When the team is away, the optional field is part of writing. Otherwise it appears after the first message. Nobody has to fill it in.
- The address is stored on the visitor's own lead, which then shows "Answers also go to you@example.com" with "Change". Waiting emails go to the new address.
- **Answers that are still unseen when the address is typed are emailed too.** Today they would be skipped, because there was no address when they were written.
- **Seen** means that the answer was visible in an open chat in a visible tab. It includes all earlier answers, so a chat opens at the first unread one. It is stored for each contact in a conversation, and cancels the emails up to that answer that wait for this contact. An email that is already on its way still arrives.
- **In a chat from the widget, only seeing an answer cancels its email.** Today any message from the customer cancels all that wait, also those that nobody saw.
- With several contacts in a conversation, an answer goes to one address, as today: that of whoever wrote last.

## Files

- The same rules as in the inbox: 10 in a message, 10 MB each, 25 MB together, and the type is checked by its content.
- They can be chosen, pasted or dropped.
- The widget loads a file with its identity. **Only PNG, JPEG, GIF and WebP are shown, and only as pictures. Everything else is downloaded and never opened:** a page opened from the widget would run as part of the customer's website.
- If the customer's site forbids such pictures, the file's name shows instead, to download.

## Visitors are untrusted

- Visitors write plain text. The server turns it into the format of messages.
- Answers have formatting, which the server has cleaned. The widget builds them from a list of allowed elements and never inserts HTML.
- Limits in 15 minutes: 60 messages for each visitor and 300 for each network, of which 5 and 20 can have files. 10 address changes for each visitor. The widget says when to try again and keeps the text. The text has at most 10,000 characters.
- A blocked visitor gets 403 as in W2, and a neutral sentence. W4 decides the rest.
- The requests are left out of the protection against requests from other sites for the reason in W2, and only these.

## Addresses

All need the visitor's identity, except `/widget/away`.

| Request | What it does |
|---|---|
| `GET /widget/away` | Says whether the team is away, and whether email works |
| `GET /widget/unread` | Says whether there is a chat and an unread answer. Isn't a use |
| `GET /widget/chats` | Lists past chats, 20 at a time |
| `POST /widget/chats` | Starts a chat with its first message |
| `GET /widget/chats/{id}` | Shows messages, 50 at a time, and whether the team is away |
| `POST /widget/chats/{id}/messages` | Writes, or takes a quick reply |
| `POST /widget/chats/{id}/seen` | Says which answer was seen |
| `POST /widget/chats/{id}/typing` | Says that the visitor is typing |
| `GET /widget/files/{id}` | Loads a file |
| `POST /widget/visitor/email` | Sets the address of a visitor who isn't signed in |
| `GET /widget/live` | The stream |

## Storage

The next free migration adds:

- for each contact in a conversation, the last answer that was seen, and when
- for each part, whether it belongs to the email side
- the ids that the widget made up, each once for a contact
- for each contact, whether the address was only typed
- the two views for visitors
- the signals for the visitor's stream, sent only for what is public

An export of a contact has what was seen. Merging a visitor into a user keeps the later of the two, and doesn't fail if both used the same id.

## Code

- `internal/conversations`: writing for visitors goes through the same code as the API, so that reopening, sharing out, response times and notifications work as they do now.
- `internal/live`: streams for visitors, apart from those for teammates.
- `internal/mailbox` and `internal/contacts`: when an answer goes out by email, and typed addresses.
- `widget/src`: the chat, without dependencies. The limits of W1 stay: 3 KiB and 25 KiB.
- `web/src/inbox`: typing in both directions, and where an answer goes.
- `docs/privacy.md` and `docs/widget-identity.md` say today that there is no chat, and get what is new here.

How the code is split, the exact names and the look within the style of W1 are left to the builder.

## Tests

- **Access:** for each address and the stream: no identity, another visitor, another user, a blocked contact, a secret that ended, a teammate's session, and an API token get nothing.
- **Private notes:** writing, changing and deleting one shows nothing in the chat, the list, the files, the unread dot, the order of the chats, the typing line or the stream.
- **Email side:** a stranger's reply and the answer to it don't show. After writing in the widget again, answers do. An answer that was begun before that is refused. A file on the email side can't be loaded by its id.
- **Typed addresses:** a stranger's new email gets a contact of its own, changing the address redirects nothing, and the API doesn't find the visitor by it.
- **Emails:** a seen answer isn't emailed, an unseen one is, and a late address gets the unseen ones, once. Writing without seeing cancels nothing.
- **Sending:** the same id twice makes one message, also at the same moment. A closed chat opens again.
- **Away:** office hours, a team's hours, a holiday, no hours, everyone away.
- **90 days:** opening restarts them, and the check in the background doesn't.
- **Hostile input:** HTML in messages and file names, a page as a file, a wrong type, too much of everything.
- **Widget:** trying again, a lost connection, a stream that is held back, a hidden tab, no `localStorage`, forgetting the device.
- **Browser, desktop and phone:** a visitor and a teammate write to each other on two origins, with typing, a file, a new page and the keyboard.

No required test measures time.

## Not in W3

- Voice, video, and messages that the team sends to people who haven't written.
- Full limits, and what a blocked visitor is told (W4).
- "Seen" in the inbox, and the page that the visitor is on.
- Proving that a typed address belongs to the visitor.
- Finding help articles in the widget.

## Decisions to record

The next free numbers: visitors see past chats. Answers come over a stream with signals of its own. What was written by email stays in the email. A typed address never finds or receives anything but answers from the chat. A seen answer isn't emailed. Checks in the background don't restart the 90 days.
