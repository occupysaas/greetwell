# V6: Tickets, design

- **Issue:** [#15](https://github.com/occupysaas/greetwell/issues/15)
- **Status:** Approved by the maintainer on 2027-01-01. Reviewed by Codex.
- **Needs:** V2 and C2, merged. **Unblocks:** I1, P1, V8.

## Goal

Some requests take days and need more than an answer: a refund, a repair, a bug. A ticket gives such a request a type, fields of its own and a state, so that the team knows what is missing and the customer knows how far it is.

It has failed, even if it works otherwise, if a customer ever learns anything from an internal ticket, or if a program that works with Intercom's tickets has to be changed for the operations we list.

## Ways to build it

| | How | For | Against |
|---|---|---|---|
| **A. A ticket is a conversation with more to it (chosen)** | A row beside the conversation has the type, the state and the fields. | Access, search, email, files, live updates, export and deletion work already. Turning a conversation into a ticket moves nothing. | Internal tickets need a strict block. |
| B. Tickets are records of their own | Own messages, own list. | Cleaner on paper. | Builds all of that again, with the rules for private notes. |

Servidora's tickets are rows of its table engine, so no code comes from there. Two ideas do: what a field was before is kept in the history, and closing follows from the state.

## Kinds of ticket

| Category | For | Who sees it |
|---|---|---|
| **Customer** | A request of a customer. A conversation becomes one, or it is made on its own. | The team, and the customer as described below |
| **Back-office** | Work behind it, for example for the accountants | Only the team |
| **Tracker** | One cause behind many conversations, such as an outage | Only the team |

Back-office and Tracker are **internal**. They are separate conversations without public parts, linked to the conversations they are about. A Tracker differs in what it is for, and in what happens when a contact is deleted.

Programs can also mark a type as internal (`is_internal`). For a type of the category Customer that gets 400, because we couldn't keep the promise. For the others it changes nothing: they are always internal.

## Types, fields and states

- **A type** has a name, a description, an emoji, a category, fields and states. The category can't change once there is a ticket of it. Types and fields can be archived, not deleted: old tickets keep them.
- **Every type starts with a title and a description.** In the API they are `_default_title_` and `_default_description_`. The app translates their names.
- **Kinds of field:** text, text with several lines, list, whole number, decimal number, yes or no, and time. Fields for files are left out, see below.
- **A list** has up to 100 items. An item keeps its id when it is renamed in the app. A program can't say that it renames one, so a changed text is a new item there. Programs send the id of the item, as the description says, and get the same id back.
- **States** belong to the whole team, and each type says which it uses. Every state is in one of four categories: submitted, in progress, waiting on the customer, resolved. Each has a name for the team and one for customers. There are four to begin with, and the app and the widget translate those as long as nobody renames them.
- A type needs at least one state that is submitted, one in progress and one resolved. New tickets get its first submitted one.
- **Only administrators** change types, fields and states. Everyone who sees conversations can read them. Changes are in the log.
- A new installation has no types. **Team → Tickets** starts with a short explanation and the button to make one. Until then, the inbox doesn't mention tickets.
- The form for a type says that customers see its name.

## How state and conversation go together

| What happens | State of the ticket | Conversation |
|---|---|---|
| A resolved state is set | That one | Closes. Snoozing and waiting end |
| One resolved state replaces another | The new one | Stays closed |
| Another state replaces a resolved one | The new one | Opens, unless the same change closes or snoozes it |
| A teammate opens or snoozes a resolved ticket | The first in progress | As they chose |
| A teammate closes one that isn't resolved | Stays | Closes |
| A resolved ticket is assigned | Stays | Stays closed, and nobody is chosen in turn. Everything else that is assigned opens, as today |
| The customer writes, and it is resolved or waiting on the customer | The first in progress | Opens, as today |
| The customer writes in any other state | Stays | Opens, as today |

- A message from a customer does all that it does today, exactly once: it opens, counts as unread and waiting, and may go to someone else. The change of the state comes on top.
- A request that contradicts itself gets 400: resolved and `open: true`, resolved or `open: false` and a time to snooze.
- All of this happens in one place, in the transaction of the change, so the API, the app, the widget and email behave alike.
- Each change of the state or a field is a part in the history, with who did it and what it was before.
- **A change of the state is never an answer.** It doesn't meet a response target, and reports don't count it.

## What customers see

**In the widget,** if the conversation is a chat, a ticket of the category Customer shows the name of its type and the customers' name of its state above the messages and in the list of chats. Each change of the state is a line in the chat. A change by a teammate counts as unread, one that Greetwell makes because the customer wrote doesn't.

**By email,** they hear about "Waiting on you" and "Resolved", with the name of the type and the state.

- It is sent like an answer from W3: in a chat after the same wait, and not at all if they have seen it there meanwhile. In a conversation by email it waits a minute.
- If the state changes again before it is sent, this notice is dropped. An answer is never dropped because of a state.
- An answer that goes out while a notice waits takes it along: one email, with the answer, its files and the state. The reply form of a ticket has the box "State", so that both happen together.
- Whether a part may be sent by email is saved with it. So nothing that was left out comes later, for example when a visitor gives an address.
- Blocked contacts and addresses that bounce get nothing, as today.

**Never:** fields, the title and description, assignments, notes, links, who changed something in an internal ticket, or that there is one. The widget's stream and the unread dot don't change because of an internal ticket either, because even its timing is private.

**A ticket that was made on its own** has no message to begin with. The customer sees the type and the state. What the teammate typed in the fields is private, and the form says so. Its first part is private and empty, and every list and page must cope with that. If nobody has written yet, answers go to the contact of the ticket.

- It is a chat, or a conversation by email with `channel: email`. In the app the teammate chooses. An internal one has no channel, and naming one gets 400.
- In the widget only whoever is signed in there **as that contact** sees it: a user with a signed token, or the visitor whose chats the contact already has. An address never opens it. Someone who can't open it there gets the answers and notices by email, if there is an address.
- This extends decision 82, which shows only what began in the widget. The reason for it stays: nothing that came by email appears there.

Customers can't make tickets themselves yet. The API keeps what programs send about that (`visible_to_contacts`, `required_to_create_for_contacts`) and answers with it, but nothing uses it.

## Internal tickets stay internal

The code isn't the only guard. The database refuses it:

- A conversation is internal from the beginning or never. That can't change.
- A public part in an internal conversation is refused, and so is a part that a contact wrote.
- An internal conversation can't come from the widget or belong to a mailbox, and nothing for it can be put in the outbox.
- It has at most one contact, the one it is about. Nobody can be added.

On top of that:

- **Replying with a comment** or as a contact gets 400. Only notes work. The app shows only the form for notes.
- `GET /conversations` and `POST /conversations/search` leave internal tickets out, and `/conversations/last/reply` never picks one. Programs written before we had tickets may pass on everything they get there. They are in the operations for tickets. A single internal one can be read and changed by its id under `/conversations` too, because the app does.
- `linked_objects` is always empty in what `/conversations` answers. Only the operations for tickets and the app show links.
- An email that claims to answer an internal ticket starts a conversation of its own.
- **The export of a contact** has what the customer saw of their tickets: the type and the state. Fields and internal tickets are only in the folder with private notes, if someone asks for it. The file itself doesn't say that there are any. The dialog for the export tells the teammate, so that they can answer a request for all data completely.
- **Deleting a contact** deletes the internal tickets about them. A Tracker stays, without a contact, because others need it. So do Back-office tickets that are still linked to someone else's conversation. The dialog says to check those for the person's name.
- **Sharing one with the customer** (`is_shared: true`) gets 400 for now. So does unsharing a customer's ticket.

## Access

- A ticket follows the rule for its conversation. Nobody sees more or less than in the inbox.
- Making, changing and linking needs the permission to write in conversations. Deleting needs that for deleting conversations, and deletes the conversation with everything in it.
- **Links show only what one may see.** Counts too. If there are others, nothing says so.
- Making a ticket from a conversation or linking needs access to both sides.
- A note with `cross_post` goes to those linked conversations that the person may write in. It is private there too. It works only for Back-office tickets, as in the description.

## Links

- An internal ticket can be linked to up to 1,000 conversations or customers' tickets, and each of them to several internal ones. Two internal tickets, or two conversations, can't be linked.
- Programs link only when they make a ticket (`conversation_to_link_id`), as in the description. In the app one can link and unlink at any time.
- Resolving an internal ticket changes nothing in what is linked.

## The API that is compatible with Intercom

The 16 operations from the contract. What the description leaves open:

- **The `id` of a ticket is that of its conversation.** `ticket_id` is a number of its own that counts up, for people.
- A conversation that is no ticket gets 404 `ticket_not_found`.
- Making a ticket from a conversation works only with a type for customers, and only once: otherwise 400.
- Required fields are checked in the app. A program may leave them out, because the description calls them required for teammates in the inbox.
- Unknown fields, wrong kinds and states that the type doesn't have get 400.
- One contact only. An unknown id gets 404. An address is looked up as everywhere, never among those a visitor typed, and becomes a new lead if nobody has it.
- A conversation with several contacts keeps them when it becomes a ticket.
- `company_id` must be a company that we have. `null` removes it, as the description says in words. The schema in our contract has to allow that.
- No `channel` means a chat, which the API calls `messenger`.
- `skip_notifications: true` tells neither the customer by email nor a teammate. The line in the chat is there all the same.
- The parts of a ticket have the names from the examples: `ticket_state_updated_by_admin`, `ticket_attribute_updated_by_admin`. If Greetwell did it, the author is the bot.
- Assignment: `assignee_id` names a teammate or a team, and 0 nobody. Teammates and teams count up apart here, so an id that is both means the teammate. `assignment` in a new ticket has a field for each.
- Searching takes the fields that the description lists, with `request`, `task` and `tracker` for the category.

## In the app

- **Inbox:** a ticket shows its type, number and state in the list. One can narrow the list to tickets, a type and a state, and save that as a view. Internal ones carry the word "Internal", not just a colour.
- **A conversation** has the action "Make a ticket", and "New internal ticket" that links it at once. Above the messages a ticket shows its type, a menu for the state, its fields with "Edit", and what it is linked to.
- **A contact** has "New ticket".
- **Team → Tickets** has types with their fields, and states.
- All of it in five languages, with the keyboard, from 320 pixels wide, and from right to left.

## Other parts of Greetwell

- **Search** finds tickets by title, number and the text in their fields, for those who may see them.
- **Notifications** for assignments and mentions work as they are. A change of state tells nobody in the team.
- **Response times** don't run for internal tickets. For others they stay as they are.
- **Reports** leave internal tickets out. Numbers about tickets themselves are for later.
- **Retention** deletes closed tickets like closed conversations, but counts from the last change of the ticket if that is later than the last message. Otherwise a repair that took months could be deleted the moment it is done. The preview uses the same rule.

## Storage

The next free migration adds types, fields with their items, states, which type uses which state, tickets with the time of their last change, links, whether a conversation is internal, whether a part may be sent by email, two kinds of parts, and the rules above. Fields are kept as JSON by the id of the field.

## Code

`internal/tickets` has the types, the operations and the links. What changes a conversation stays in `internal/conversations`, which knows about the state. `web/src/tickets` has the forms and the panel, `web/src/admin` the page for types. Exact names are left to the builder.

## Tests

- **Internal stays internal:** for each way out (the widget's list, chat, files, stream and dot, email, export, the lists of the compatible API and the links in them) with a note, a file, a change of state, a field and a link. The same again straight in the database.
- **Access:** someone who sees only their own conversations, one who may only read, one without conversations, one who isn't an administrator, and links to something they can't see, also in counts and in `cross_post`.
- **State:** each row of the table, through the API, the app, the widget and email. Two changes at the same moment.
- **Email:** seen in time, changed back in time, together with an answer, a blocked contact, nobody has written yet, `skip_notifications` and an address that comes later. An answer with files is sent exactly once, whatever the state does.
- **Numbers:** a change of the state meets no response target and is in no report as an answer.
- **Made on its own:** in every list, in the widget as that contact, as another visitor with the same address, and with an answer by email.
- **Operations:** each against the contract, with the examples of the description in our own words.
- **Types:** archived with tickets, a renamed item, a state that a type stops using while tickets have it, the last one of a category.
- **Together:** merging contacts, deleting one, removing text, retention.
- **Browser, desktop and phone:** a visitor writes, a teammate makes a ticket and asks for something, the visitor sees it and answers, and the teammate resolves it. An administrator makes a type. With the keyboard, and checked for accessibility in English and Hebrew.

## Not in V6

- Customers who make tickets in the widget, and a portal.
- Sharing an internal ticket with the customer.
- Writing to everyone who is linked to a Tracker at once.
- Fields for files. Making one gets 400. Files can go in notes.
- Changing the type of a ticket, or making it an ordinary conversation again.
- Rules that run when a state changes (V8), numbers about tickets, and webhooks (P2).

## Decisions to record

The next free numbers: a ticket is a conversation. What customers see of one, and when they get an email. Internal tickets can't have anything public, and the database makes sure. Lists of conversations leave them out. Sharing them is refused for now. Required fields bind people and not programs. A customer's answer puts a resolved or waiting ticket in progress. Retention counts from a ticket's last change, which changes 57. A ticket made by a teammate shows in the widget to its contact, which extends 82. Trackers outlive their contact.
