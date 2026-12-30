# C1: Contacts and companies

Status: draft for maintainer approval (2026-12-30). Issue: [#6](https://github.com/occupysaas/greetwell/issues/6).

## Goal

Support staff can find a person, see who they are and which company they belong to, and write a note
about them. Programs written for Intercom can do the same through the 25 operations that F4 planned.

A contact is a **lead** (someone who wrote to us) or a **user** (someone whom the customer's own
product knows).

## When a lead and a user are the same person

- **Merge by itself when the email address matches.** Tidy, but unsafe: a visitor can type anyone's
  address into the widget, and would then be joined to that person's conversations.
- **Merge only when a person or a program asks (proposed).** The profile shows other contacts with the
  same address, with a "Merge" button. The API has `POST /contacts/merge`.
- **Merge by itself once the address is proven.** Good later, but nothing proves one before W2 and E1.

What a merge does:

- Only a lead merges into a user, as the description says. It can't be undone, so the app asks first.
- The user's values stay. Empty ones are filled from the lead. Notes and companies move over, and in
  V1 the conversations.
- The lead's id then gives 404. We remember where it went, so that the widget can follow later.

## Who can be there twice

The description doesn't say. We choose:

- An `external_id` belongs to one contact. A second one gets 409.
- Leads may share an email address, because nobody has checked it.
- A user without an `external_id` can't have another user's address, and gets 409. With one, they can:
  families and small companies share addresses.
- Archived contacts count too. The message has the id of the one that exists.

## Who may do what

Until A1, everyone who can sign in sees and edits all contacts and companies. **Only administrators
delete.** One function decides, so that A1 has one place to change. Notes are for teammates only.

## How the API behaves

| Subject | Choice | From the description? |
|---|---|---|
| Contact and company ids | 24 characters, 0-9 and a-f, hard to guess. I1 can keep the ids from Intercom, so other programs go on working | The length |
| Lists of contacts | 10 at a time, at most 150, with `starting_after`. The contract gets both parameters, which the description only has in its text | Yes |
| Search | All its operators, 15 filters in a group, 2 levels, 50 at a time. Dates count as whole days, in UTC until there is a time zone setting | Yes, but for UTC |
| Upper and lower case | Makes no difference in a search | No |
| Fields we don't fill yet, tags, segments and custom attributes | 400 when searched or written. Ignoring them would give wrong results or lose data. In answers they are null or empty | No |
| Archive | Out of lists and searches until restored. Still found by id | Partly |
| Block | A mark that the profile shows. The widget, email and conversations will refuse the person. The app can take it back, for which Intercom's API has nothing | Partly |
| Delete a contact | Gone for good, with its notes | Yes |
| Delete a company | Gone for good, and contacts are detached. The description keeps a record that nothing can read | Partly |
| `company_id` | Needed through the API, and never changes. The app makes one if it is left empty | Yes, but for the app |
| Companies without users | Not in the API's lists. The app shows them | Yes |
| Scroll through companies | Works, without its limits of one at a time and one minute | Yes |
| Notes | Kept as plain text. HTML that is sent becomes text, and answers put it in `<p>` | The `<p>` |

## In the app

- **Contacts** and **Companies** in the navigation: a list with a search box for name, email or phone,
  and tabs for users, leads and archived ones. At most 100 on a page.
- **A click opens the profile** in the large dialog: details, companies, notes and possible duplicates.
  V3 puts the same profile beside a conversation.
- **Small dialogs** create, edit, add to a company, and merge. People and companies are picked by
  searching, never by typing an id.
- **Avatars are initials.** Loading a picture from an address that a visitor chose would tell them who
  looks at it.

## Changes to other items

- **Accounts get their number here,** not in A1, because `owner_id` and the author of a note need it.
- **`GET /admins` moves from A1 to C1,** to pick an owner.

## How it is built

- `internal/contacts`: tables `contacts`, `companies`, `contact_companies`, `contact_notes` and
  `merged_contacts`. Text search uses PostgreSQL's `pg_trgm`, which comes with it.
- Our own API gets what the app needs and Intercom's doesn't have: lists with the search box and
  archived contacts, possible duplicates, and unblock.
- `web/src/contacts` for the pages and the profile. The mock server learns the new operations.

## Checks

- Every operation against the contract, also signed out, and deleting as someone who isn't an
  administrator.
- Two requests at once can't make the same user twice, or merge one lead into two users.
- A merge loses no note or company.
- Names and notes with HTML in them show as text.
- Every search operator, and each kind of field with a wrong value.
- The pages by keyboard, on a phone, and in dark and light.

## Out of scope

Custom attributes, tags and segments (C2), roles (A1), exports (A2), import (I1), and proving who a
visitor is (W2).

## Where this comes from

Intercom-OpenAPI `descriptions/2.14` at `5b910908fe227659f32c6c986b3944c04043e3a8`. Where it says
nothing, the choice is ours and goes in `docs/compat/decisions.md`.
