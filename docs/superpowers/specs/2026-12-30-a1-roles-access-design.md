# A1: Roles and access, design

- **Issue:** [#8](https://github.com/occupysaas/greetwell/issues/8)
- **Status:** Written while the maintainer was away, after "keep going". The decisions are for the maintainer to confirm in the pull request.
- **Source:** our own design. `GET /me` and `GET /admins/{admin_id}` follow Intercom's OpenAPI description 2.14.

## Goal

An administrator decides in the web app who works here and what they may do. One package decides access, and every path asks it.

## Decisions

1. **Administrators may do everything.** Only they manage people and roles, and only they do something in someone else's name. A role can't give this away, so nobody can raise their own rights.
2. **Everyone else has exactly one role.** A role says which conversations they see (all, only their own and unassigned ones, or none), and which of these they may do: write in conversations, delete conversations, see contacts, change contacts, delete contacts. Contacts here includes companies and notes on contacts.
3. **Members see every conversation by default.** Small teams help each other, and hiding is a choice. "Only their team's" comes with teams (V2).
4. There is one role from the start, Member: sees all, writes in conversations, sees and changes contacts. It can be changed but not deleted. New people have it unless someone chooses another.
5. **What someone can't see doesn't exist for them:** 404 for one conversation, and lists, searches and counts leave it out. What their role never allows is 403.
6. Who sees a conversation also sees the names and addresses of the people in it, without the permission to see contacts.
7. **Rights are read with each request.** A change works at once, also for API tokens, which have the rights of their account.
8. Managing people needs the web app's session, not a token. A leaked token must not make accounts.
9. At least one active administrator stays. A role that someone has can't be deleted.
10. Deactivating ends sessions and tokens for good. A new password ends the sessions. An address can't be changed, because single sign-on finds people by it.
11. Accounts are never deleted here, because their name belongs to what they wrote. A2 looks at this again.

## How it works

`internal/access` has the permissions and the rules. `auth` loads them with the user. Contacts, conversations, files, live updates and presence ask it. Changes that live updates announce are only ids, and the page then asks the API.

## Pages

"Team", for administrators, with the tabs People and Roles. Creating and editing are small dialogs. Buttons that someone may not use aren't there.

## Tests

- Someone whose role allows nothing tries every operation that the server has. A new one that isn't on the list of open ones fails the test.
- Someone who only sees their own conversations: list, search, count, one, files, reply, `last`, assign, redact, presence.
- The last administrator, also when two are taken away at once.

## Out of scope

Teams (V2), a log of who did what (A2), invitations by email (N1 brings email to teammates), approval steps.
