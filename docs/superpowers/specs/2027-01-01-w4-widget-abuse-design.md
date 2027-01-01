# W4: Limits and spam checks, design

- **Issue:** [#21](https://github.com/occupysaas/greetwell/issues/21)
- **Status:** Draft, reviewed by Codex. The maintainer approved the approach on 2027-01-01.
- **Needs:** W3, merged. **Unblocks:** I2.

## Goal

The widget is open to the whole internet. One person, or one program, must not be able to fill the inbox, the disk or the team's day, and someone who was blocked must not be back a minute later. People who just want help must notice nothing of this.

It has failed, even if it works otherwise, if an innocent visitor is shut out without the team being able to see and undo it, or if a spammer can switch the chat off for everyone.

## Decided by the maintainer

- **A blocked visitor's message is refused and not saved.** They see "Chat is unavailable", as today. It never looks as if it was sent.
- **Blocking can include the network.** Someone who blocks a visitor can also stop new visitors from the same network for 24 hours. It is off by default. Signed-in users and existing visitors aren't affected.
- **Daily limits and limits on reading** are added to those of W3.
- **In a flood, administrators are told, and the chat stays open.**
- **Programs are refused** as files from visitors.
- **Administrators see a hint** while any website can use the widget.
- **No puzzles.**

## Ways to make blocking hold

| | How | For | Against |
|---|---|---|---|
| **A. The visitor, and the network if chosen (chosen)** | A tick box in the dialog for blocking, for 24 hours. | Holds when it is needed. The person who blocks decides. | A teammate has to judge whether others share the network. |
| B. Only the visitor | As today. | Simplest. Keeps nothing about networks. | Clearing the browser's data gets around it. |
| C. Always the network too | Automatic. | Strongest. | Shuts out offices, schools and mobile networks for one person. |

Recognizing a browser by its features was ruled out: it follows people without asking them.

## Networks

A network is what W2 already counts by: one IPv4 address, or the /64 of an IPv6 address, behind the proxies that `GREETWELL_PROXIES` names.

- When a visitor who isn't signed in writes, the server keeps the **keyed hash** of their network and the time with the contact. A new message replaces it, or removes it if its network is hidden. After 24 hours it no longer counts, and the next cleanup deletes it.
- The key is random, and made by the server when it is first needed. The hash alone doesn't give the address away. Whoever has the whole database can work it out, and `docs/privacy.md` says so.
- The widget's counters use the keyed hash too, and its warnings in the server log name neither the address nor the hash. Today they name the address.
- It never leaves the server: not in the app, the API, webhooks, the export or the log. The app only learns **whether** a network can be blocked.
- If a proxy hides the network, nothing is kept, and the box isn't offered.
- Deleting a contact deletes it. Merging a visitor into a user drops it.

## Blocking

The action **Block** on a contact opens a small dialog. It says what blocking does, and has the box "Also stop new visitors from this network for 24 hours", with the hint "Others in the same office or on the same mobile network may be stopped too." The box shows only if the network is known.

- **The API that is compatible with Intercom** keeps its `block`, which never includes the network. The app uses an address of its own.
- It needs the permission to edit contacts, as today.
- Blocking both happens together or not at all. If the visitor's network changed, ended or became unknown after the dialog opened, nothing happens and the dialog asks again. Otherwise a teammate could block an office that they never meant.
- **Who is stopped:** visitors who aren't signed in, write from that network, and have no chat in the widget from before it was blocked. This is checked for every message, also in a chat that began meanwhile on another network. A secret alone isn't enough, or a spammer could keep a supply of them. They see the same sentence as someone who is blocked.
- **Who isn't:** signed-in users, visitors with an earlier chat, and everyone who only looks at the widget.
- **Each contact has a block of the network of its own.** The network is blocked while any of them lasts. Blocking it again for the same contact starts the 24 hours again, but "before it was blocked" still means the first time without a gap.
- **Undoing it:** unblocking the contact lifts only the block that came with it. **Team → Widget** lists the networks that are blocked now, with the contacts it was for, who did it and when it ends. Its button lifts all blocks of that network. It never shows an address.
- If that contact is deleted, the block of the network stays until it ends, without a name.
- Blocking and lifting a network are written to the log. The end of the 24 hours isn't.
- Sending and creating a visitor both answer 403 `blocked`, and the widget shows the sentence for both. 429 is only for limits. The blocked screen doesn't offer "Forget this device", because that would be a button for getting around the block. Signing in still works there.
- A stream that is open when its visitor is blocked ends at its next check.

## Limits

All are for each visitor and for each network. W3's limits for 15 minutes stay, also those for messages with files: 5 and 20.

| What | Visitor | Network |
|---|---|---|
| New visitors in 15 minutes | | 30 (as today) |
| New visitors in 24 hours | | 200 |
| Messages in 15 minutes | 60 (as today) | 300 (as today) |
| Messages in 24 hours | 300 | 2,000 |
| Files in 24 hours | 100 MB | 500 MB |
| Reading chats, messages and the unread dot in 15 minutes | 600 | 6,000 |
| Downloads of files in 15 minutes | 200 | 2,000 |
| Settings, away and help search in 15 minutes, each counted apart | | 6,000 |

- **A visitor** is the contact, or for signed-in users the id from their token, because they may have no contact yet.
- **Signed-in users** don't count towards a network's limits for 24 hours and aren't stopped by them, because the site vouches for them. Their own limits apply.
- **What didn't happen costs nothing:** a refused or failed message or new visitor isn't counted, and neither is sending the same message again. Wrong secrets and tokens still count, as in W2.
- **Each counter has its own end,** and every cleanup goes by it, also the one at sign-in. Today that deletes everything older than 15 minutes.
- If loading the settings is refused, the widget tries again when `Retry-After` says so, instead of staying away.
- **Limits for writing** are counted in the database, in the same transaction as the message. **Limits for reading** are counted in the memory of each server, because counting in the database would cost more than the reading. A restart forgets them.
- The memory for that is bounded. If it is full, the oldest counters go first.
- Every refusal is a 429 with `Retry-After`. The widget keeps the text and the files. If the wait is longer than an hour, it says "You've reached today's limit. Try again tomorrow." rather than a number of minutes.
- If a proxy hides the network, only the limits for each visitor work, and anyone can get a new visitor. **Team → Widget** then says so, and points to `GREETWELL_PROXIES`.
- There is no limit for all visitors together, because a spammer could use it up for everyone.

## Floods

A flood is when in the last hour **at least 50** chats were started by visitors who aren't signed in, and that is **more than five times** the average hour of the seven days before. Whether someone was signed in is saved when the chat begins, so that signing in later doesn't change the count. Chats from before this update count as not signed in.

- Each active administrator gets a notification, in the list and by email as they chose: "Unusually many new chats from the widget: 73 in the last hour". It opens **Team → Widget**.
- These are the only notifications without a conversation. Listing, counting, marking and emailing them check each time that the person is an active administrator.
- It comes at most once in 24 hours. Several servers send it once.
- Administrators can turn it off like the other kinds.
- Nothing closes or is hidden. Administrators can turn off the widget or block networks.
- The check runs in the background, once every few minutes, and not while someone writes.

## Files

A message from a visitor is refused if one of its files is a program:

- **By name,** after cleaning it and ignoring dots and spaces at the end: `.exe .com .scr .pif .msi .msp .bat .cmd .ps1 .vbs .vbe .js .jse .wsf .wsh .hta .lnk .cpl .reg .jar .app .dmg .pkg .deb .rpm .apk .sh`, in any case.
- **By content:** it starts with `MZ` (Windows), `7F 45 4C 46` (Linux), `FE ED FA CE`, `FE ED FA CF`, `CE FA ED FE`, `CF FA ED FE` or `CA FE BA BE` (macOS, and Java), or `#!`. For `MZ`, the header must also point to `PE`, `NE`, `LE` or `LX`, so that a text that begins with these letters passes.

The answer says which of the files it was, by position, because two can have the same name. The widget names the file and says "Programs can't be sent. Put it in a ZIP file if the team asked for it." The text and the other files go back into the message field, so that trying again doesn't send the program again. Greetwell doesn't look into archives and isn't a virus scanner, and the documentation says so. Files from email and from teammates stay as they are.

## Which sites

While the list of allowed sites is empty, **Team → Widget** shows "Any website can use your widget. List your sites to change that", with the button that opens the settings. The list only binds browsers: a program can claim any site. The page and the documentation don't promise more.

## Storage

The next free migration adds:

- the key for the hashes
- for a contact, the hash of the last network and when
- blocked networks: the hash, since when, until when, for which contact, and by whom
- for a chat, whether a visitor who wasn't signed in began it
- an end for each counter, and amounts
- notifications without a conversation, only for this kind, and when the last flood was reported

`internal/retention` deletes what has ended.

## Code

- `internal/auth/limits.go`: windows, amounts, and counters in memory.
- `internal/widgetauth` and `internal/conversations`: where new visitors and messages are refused.
- `internal/contacts`: blocking with the network, and the list.
- `internal/files`: what is a program.
- `internal/notifications`: the kind for floods. `internal/widget`: the check.
- `web/src/contacts`, `web/src/admin` and `widget/src`: the dialog, the page and the sentences, in all five languages.
- `docs/privacy.md` and `docs/widget-identity.md`.

Exact names and how the code is split are left to the builder.

## Tests

- **Blocking a network:** a new visitor is refused. So is one whose secret is older than the block but who never wrote, and one who began a chat elsewhere after it. A signed-in user, a visitor with an earlier chat, and another network aren't. It ends after 24 hours, by changing the time in the database. Unblocking lifts it, but not if another contact's block of the network lasts. A network that changes while the dialog is open isn't blocked.
- **Access:** someone who may only read contacts can't block a network. Only administrators see the list or lift one from it. The hash is in no answer, export, webhook or log entry.
- **The compatible API:** `block` answers as before and blocks no network.
- **Limits:** each at its edge, two messages at the same moment, the same message again, a refused one, a signed-in user in a network that is full, a hidden network, and a sign-in that cleans up while a daily limit runs.
- **Memory:** many made-up networks don't make it grow without end.
- **Floods:** below 50, a busy site, a quiet one, twice in a day, two servers, visitors who sign in before the check, a deactivated administrator, one who lost the role before the email, and a teammate who isn't one. Existing notifications still work, and none without a conversation breaks the list, the count or the emails.
- **Files:** each ending, capital letters, `invoice.pdf.exe`, `a.exe.`, a hidden direction mark, a program called `.pdf`, two files with the same name, and that ordinary documents and pictures pass.
- **Browser, desktop and phone:** a teammate blocks a visitor with the network, the visitor clears the browser's data and is refused, an administrator lifts it, and the visitor can write. With the keyboard, and checked for accessibility.

Limits are tested with changed times and not by waiting. No required test measures time.

## Not in W4

- Services that rate spam, and guessing from the text whether it is spam.
- Limits that administrators set themselves.
- Blocking networks by typing an address, and blocks for longer than 24 hours.
- Programs in emails.

## Decisions to record

The next free numbers: a blocked visitor is refused openly. A network is blocked only by choice, for 24 hours, and never for people the team already knows. Networks are kept as keyed hashes for 24 hours. A flood is reported and closes nothing. Visitors can't send programs. Limits for reading are counted in memory.
