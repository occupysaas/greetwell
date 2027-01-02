# Tickets

Use a ticket when a request takes more than one answer. For a repair, for example, you can
keep the serial number with the conversation and tell the customer when the repair is done.

## Set up a type

As an administrator, open **Team → Tickets** and choose **New type**. Choose a category.

| Category | When to use it | Who can follow it |
|---|---|---|
| Customer | A repair for a customer | The team and the customer |
| Back-office | A payment the accounts team needs to check | Only the team |
| Tracker | An outage that several customers reported | Only the team |

**Customers see the name of a Customer type.** Give it a name like “Repair”. Keep details
about the person or their order in the fields. Every type starts with a title and description.
You can add text, a list of choices, a whole or decimal number, a yes or no, or a date and time.
For a file, attach it to a private note.

States have a name for the team and one for customers. Choose which states the type uses.
It needs at least one each for **Submitted**, **In progress** and **Resolved**.
**Waiting on customer** is optional. If you drop a state from a type, tickets already in
that state keep it until they move on. Once a type has tickets, its category is fixed.
Archive a type to stop using it for new tickets.

## Follow a request

Open the conversation and choose **Make a ticket**. The messages and contacts stay together.
To start without a message, open the contact and choose **New ticket**, then **Chat** or
**Email**. Email needs an enabled default mailbox. Send an answer if you want to explain
what happens next. The customer can't read what you put in the fields.

A ticket starts in the type's first submitted state. You can change the state above the
messages or choose it while answering. A state change alone doesn't count as an answer.

- When you need the serial number, ask for it and choose **Waiting on customer**.
  When the customer writes back, the ticket moves to the first **In progress** state.
- Choose **Resolved** to close the conversation and end any snooze. Closing the
  conversation on its own leaves the ticket's state alone.
- If the customer writes again after resolution, the conversation opens and the ticket
  goes back to **In progress**. Opening or snoozing a resolved ticket also puts it back
  in progress. Assigning it leaves it resolved and closed.

Use **Tickets only** in the inbox and filter by type or state. The same access rules
apply as for conversations. Deleting a ticket deletes the whole conversation.

## What customers see

In a chat, the widget shows the type and the state name for customers in the list
and above the messages. Each change appears in the chat. A teammate's change counts as
unread. The automatic change when the customer writes doesn't.

Greetwell can email the type and state when you choose **Waiting on customer** or
**Resolved**. In a chat it waits as long as for an unseen answer. In an email conversation
it waits a minute. An answer can carry the news sooner. If an
answer is still waiting to go out, the notice waits and goes with it. Seeing the change in chat or
changing the state again before delivery cancels the notice. See [ticket emails](email.md#ticket-emails).

The title, description, other fields, assignments, notes and links stay with the team.
Customers can't make tickets themselves.

## Internal tickets

Choose **New internal ticket** in a conversation to link a Back-office ticket or Tracker
to it. You can link the same internal ticket to as many as 1,000 conversations, including
Customer tickets. You see only the links you have access to.

Write private notes on the internal ticket. It has no chat or email, and customers see
no sign of it. Resolving it leaves the linked conversations alone. For example, after
an outage, answer each customer in their own conversation. Internal tickets don't count
in reports or have response targets.

See [what an export includes and what survives deletion](privacy.md) and [known gaps](known-gaps.md).

## For programs written for Intercom

The [list of operations](../api/operations.json) covers ticket types, fields, listing
states, converting a conversation, creating, reading, updating, deleting and searching
tickets, replies and tags. Allow for these choices in Greetwell.

- Use the conversation's `id` for the ticket. `ticket_id` is the separate number people
  see. An ordinary conversation gets 404 `ticket_not_found`. Convert it only once,
  to a Customer type. For category searches use `request`, `task` and `tracker` respectively
  for Customer, Back-office and Tracker.
- For a new ticket give one contact by id, external id or email. An unknown address
  creates a lead. Addresses typed by visitors don't count as matches. For chat omit
  `channel` even though the answer says `messenger`. For email send `"channel": "email"`.
  Internal tickets refuse a channel.
- The app checks required fields. The compatible API lets you omit them. Use
  `_default_title_` and `_default_description_` for the built-in fields and item ids
  for list values. When updating a list, send `list_items` as comma-separated text.
  Changed text makes a new item. Rename it in the app to keep its id.
  File fields and `allow_multiple_values: true` get 400. Neither `visible_to_contacts`
  nor `required_to_create_for_contacts` gives customers access to fields.
- Set `company_id` to an existing company or clear it with `null`. For `assignee_id`,
  0 clears the assignment. If a team and a teammate have the same id, the teammate wins.
  With `skip_notifications: true`, the customer gets no email and teammates get no
  notification. A public state change still appears in chat.
- Back-office and Tracker types are always internal. A Customer type refuses
  `is_internal: true`. Changing `is_shared` gets 400. Conversation lists, conversation
  search and `/conversations/last/reply` skip internal tickets. An account with access
  can still open one by id. Keep those responses private.
- Conversation responses leave `linked_objects` empty. Use the ticket operations to
  see links. Set `conversation_to_link_id` when creating an internal ticket, or use
  the app to link or unlink later. On a Back-office note, `cross_post: true` copies
  the note as a private note to linked conversations where the writer can reply.
