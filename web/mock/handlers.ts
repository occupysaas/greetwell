// What the mock server knows by itself. Types come from the contract. Every other
// operation gets an answer made from its schema, in sample.ts.
import type { OperationId, Reply, RequestBody } from './contract.ts'
import { ada, admins, conversation as blankConversation, fromAdmin, fromContact, inboxItem, newCompany, newContact, newNote, newPart, type Author, type Company, type Contact, type Conversation, type State } from './data.ts'
import type { Schemas } from '../src/api/client.ts'
import { ApiError, notFound } from './errors.ts'

export interface Context<Id extends OperationId> {
  state: State
  params: Record<string, string>
  query: URLSearchParams
  body: RequestBody<Id>
}
type Handlers = { [Id in OperationId]?: (c: Context<Id>) => Reply<Id> | Response }
const gone = (to: string) => new Response(null, { status: 303, headers: { Location: to } })
const now = () => Math.floor(Date.now() / 1000)
/** Custom attributes with some of them changed. Null removes one. */
const merged = (before: unknown, sent: unknown) => Object.fromEntries(Object.entries({ ...(before as object), ...(sent as object) }).filter(([, value]) => value !== null))
/** Finds by id, or answers 404. */
const find = <T extends { id: string }>(list: T[], id: string | undefined): T => {
  const found = list.find((one) => one.id === id)
  if (!found) throw notFound()
  return found
}
/** One page of a list. The rest is asked for with the last id of the page before. */
function page<T extends { id: string }>(list: T[], query: URLSearchParams) {
  const size = Number(query.get('per_page') ?? 20)
  const start = list.findIndex((one) => one.id === query.get('starting_after')) + 1
  const shown = list.slice(start, start + size)
  const last = shown.at(-1)
  return {
    shown,
    total_count: list.length,
    pages: {
      type: 'pages' as const, page: Math.floor(start / size) + 1, per_page: size, total_pages: Math.ceil(list.length / size),
      ...(last && start + size < list.length && { next: { per_page: size, starting_after: last.id } }),
    },
  }
}
/** What was written. An avatar is an address there, and an object in answers. */
const given = ({ avatar, ...body }: { avatar?: string | null }) => ({
  ...Object.fromEntries(Object.entries(body).filter(([, value]) => value !== undefined && value !== null)),
  ...(avatar !== undefined && { avatar: avatar === null ? null : { type: 'avatar', image_url: avatar } }),
})

const taken = () => new ApiError(409, 'There is already one with these details.')
/** Users are told apart by external_id, or else by email. Leads may be alike. */
function refuseTwin(state: State, contact: Contact) {
  const twin = state.contacts.some((c) => c !== contact && ((contact.external_id && c.external_id === contact.external_id)
    || (contact.role === 'user' && !contact.external_id && contact.email && c.role === 'user' && c.email === contact.email)))
  if (twin) throw taken()
}
const companiesOf = (state: State, id: string) => state.companies.filter((c) => state.links.some((l) => l.contact === id && l.company === c.id))
const peopleOf = (state: State, id: string) => state.contacts.filter((c) => !state.archived.has(c.id) && state.links.some((l) => l.company === id && l.contact === c.id))
const usersOf = (state: State, id: string) => peopleOf(state, id).filter((c) => c.role === 'user').length
const showCompany = (state: State, company: Company): Company => ({ ...company, user_count: usersOf(state, company.id) })
const networkMark = (c: Contact) => c.role === 'lead' ? 'mark-' + c.id : null
const summary = (state: State, c: Contact) => ({ id: c.id, role: c.role as 'user' | 'lead', name: c.name ?? null, email: c.email || null, phone: c.phone ?? null, archived: state.archived.has(c.id), blocked: state.blocked.has(c.id) })
const short = (c: Contact) => ({ type: 'contact' as const, id: c.id, external_id: c.external_id })
/** Each word of the search is in one of the texts. */
const matches = (query: URLSearchParams, ...texts: (string | null | undefined)[]) =>
  (query.get('q') ?? '').toLowerCase().split(/\s+/).every((word) => texts.some((text) => text?.toLowerCase().includes(word)))
function deletion(state: State, id: string) {
  const chats = state.conversations.filter((c) => c.contacts?.contacts?.some((one) => one.id === id))
  const shared = (c: Conversation) => c.contacts?.contacts?.some((one) => one.id !== id)
  const kept = chats.filter((c) => internal(state, c.id) && (ticketSummary(state, c.id)?.category === 'Tracker'
    || linked(state, c.id).some((other) => shared(find(state.conversations, other)))))
  return { chats, kept, removed: chats.filter((c) => !shared(c) && !kept.includes(c)) }
}

/** Everything about a contact but the contact. */
function forget(state: State, id: string) {
  for (const group of state.networks) {
    for (const block of group.blocks) if (block.contact?.id === id) block.contact = null
  }
  state.contacts = state.contacts.filter((c) => c.id !== id)
  state.links = state.links.filter((l) => l.contact !== id)
  state.notes = state.notes.filter((n) => n.contact.id !== id)
  const { chats, removed } = deletion(state, id)
  for (const c of chats) {
    if (c.contacts) c.contacts.contacts = c.contacts.contacts?.filter((one) => one.id !== id)
    if (removed.includes(c)) for (const other of linked(state, c.id)) link(state, c.id, other, false)
  }
  state.conversations = state.conversations.filter((c) => !removed.includes(c))
  state.tickets = state.tickets.filter((t) => !removed.some((c) => t.id === c.id))
}

const teamOf = (body: Schemas['TeamChange']) => ({ name: body.name, admin_ids: body.members.map(Number), distribution_method: body.distribution, assignment_limit: body.most ?? null })
const showPerson = (state: State, p: State['people'][number]) => ({ ...p, roleName: state.roles.find((r) => r.id === p.role)?.name ?? null })
const showRole = (state: State, r: State['roles'][number]) => ({ ...r, people: state.people.filter((p) => p.role === r.id).length })

/** The conversations of a view. */
function inView(state: State, f: { state: string; assignee: string; team: string; sort: string; mentioned?: boolean; ticket?: string; ticketType?: string; ticketState?: string }) {
  const mine = state.teams.filter((team) => team.admin_ids?.includes(1)).map((team) => team.id)
  const fits = (wanted: string, id: string | undefined, own: boolean) => wanted === 'any' || (wanted === 'none' ? !id : ['me', 'mine'].includes(wanted) ? own : wanted === id)
  const shown = state.conversations.map((c) => inboxItem(c, state.contacts, state.teams, state.mentions, state.notices, ticketSummary(state, c.id))).filter((c) =>
    (!f.ticket || (c.ticket && (f.ticket === 'any' || (f.ticket === 'customer') === (c.ticket.category === 'Customer')))) &&
    (!f.ticketType || c.ticket?.type === f.ticketType) && (!f.ticketState || c.ticket?.state === f.ticketState) &&
    (!f.mentioned || state.mentions.some((m) => m.conversation === c.id && m.person === '1')) && (f.state === 'any' || c.state === f.state) && fits(f.assignee, c.assignee?.id, c.assignee?.id === '1') && fits(f.team, c.team?.id, !!c.team && mine.includes(c.team.id)))
  return shown.sort((a, b) => (f.sort !== 'newest' ? (a.waitingSince ?? Infinity) - (b.waitingSince ?? Infinity) || 0 : b.activeAt - a.activeAt))
}
const showView = (state: State, v: State['views'][number]) => ({ ...v, open: inView(state, v).length })

/** Adds a part to a conversation. */
function happened(state: State, conversation: Conversation, kind: string, body: string | null, author: Author) {
  const list = conversation.conversation_parts
  list.conversation_parts.push(newPart(state.nextId++, kind, body, author, now()))
  list.total_count = list.conversation_parts.length
  conversation.updated_at = now()
  return conversation
}

function ticketField(state: State, field: Schemas['SaveTicketField'], builtIn = false): Schemas['TicketField'] {
  return {
    id: field.id ?? String(state.nextId++), name: field.name, kind: field.kind, builtIn,
    description: field.description ?? '', required: field.required ?? false, archived: field.archived ?? false,
    multiline: field.multiline ?? false, items: (field.items ?? []).map((item) => ({
      id: item.id ?? String(state.nextId++), text: item.text, archived: item.archived ?? false,
    })),
  }
}

function saveType(state: State, body: Schemas['SaveTicketType'], id?: string) {
  const type: Schemas['DeskTicketType'] = id ? find(state.ticketTypes, id) : {
    id: String(state.nextId++), name: '', category: 'Customer', description: '', icon: '🎟️', archived: false,
    states: state.ticketStates.slice(0, 4).map((s) => s.id),
    fields: [ticketField(state, { name: '_default_title_', kind: 'string', required: true }, true),
      ticketField(state, { name: '_default_description_', kind: 'string', multiline: true }, true)],
  }
  const { fields, ...rest } = body
  Object.assign(type, rest)
  if (fields) {
    const keep = type.fields.filter((f) => !fields.some((sent) => sent.id === f.id))
    const sent = fields.map((f) => ticketField(state, f, type.fields.find((old) => old.id === f.id)?.builtIn))
    type.fields = id ? [...sent, ...keep] : [...keep, ...sent]
  }
  if (!id) state.ticketTypes.push(type)
  return type
}

function attribute(field: Schemas['TicketField']): Schemas['ticket_type_attribute'] {
  return {
    type: 'ticket_type_attribute', id: field.id, name: field.name, description: field.description, data_type: field.kind,
    default: field.builtIn, archived: field.archived, required_to_create: field.required, required_to_create_for_contacts: false,
    visible_on_create: true, visible_to_contacts: true, input_options: { multiline: field.multiline, list_items: field.items },
  }
}

function showTicketState(s: Schemas['DeskTicketState']) {
  return { type: 'ticket_state', id: s.id, category: s.category, internal_label: s.name ?? s.category, external_label: s.customerName ?? s.category }
}

function showType(state: State, type: Schemas['DeskTicketType']): Schemas['ticket_type'] {
  return {
    type: 'ticket_type', id: type.id, name: type.name, icon: type.icon, category: type.category, description: type.description,
    archived: type.archived, ticket_type_attributes: { ticket_type_attributes: type.fields.map(attribute) },
    ticket_states: { data: type.states.map((id) => showTicketState(find(state.ticketStates, id))) },
  }
}

function makeTicket(state: State, chat: Conversation, typeId: string, fields: unknown, channel?: string, standalone = false) {
  const type = find(state.ticketTypes, typeId)
  if (type.archived || (type.category !== 'Customer' && (!standalone || channel)) || state.tickets.some((t) => t.id === chat.id)) throw new ApiError(400, 'Choose another ticket type or conversation.')
  const first = state.ticketStates.find((s) => type.states.includes(s.id) && s.category === 'submitted')!
  const ticket: State['tickets'][number] = {
    type: 'ticket', id: chat.id, ticket_id: String(state.tickets.length + 1), category: type.category,
    ticket_type: showType(state, type), ticket_state: showTicketState(first), ticket_attributes: merged({}, fields) as Schemas['ticket_custom_attributes'],
    contacts: chat.contacts, open: chat.open, channel: type.category === 'Customer' ? channel ?? 'messenger' : null, is_shared: type.category === 'Customer', created_at: now(), updated_at: now(),
  }
  state.tickets.push(ticket)
  recordChanges(state, chat, ticket, null, {})
  return ticket
}

type Ticket = State['tickets'][number]
const internal = (state: State, id: string) => state.tickets.some((t) => t.id === id && !t.is_shared)
function ticketSummary(state: State, id: string): Schemas['InboxTicket'] | null {
  const t = state.tickets.find((one) => one.id === id)
  return t ? { number: t.ticket_id!, title: String(t.ticket_attributes?._default_title_ ?? ''), category: t.category!, type: t.ticket_type!.id!, state: t.ticket_state!.id! } : null
}

function linked(state: State, id: string) {
  return state.ticketLinks.filter((pair) => pair.includes(id)).map(([a, b]) => a === id ? b : a)
}

function link(state: State, a: string, b: string, add: boolean) {
  find(state.conversations, a)
  find(state.conversations, b)
  if (internal(state, a) === internal(state, b)) throw new ApiError(400, 'Choose one internal ticket.')
  state.ticketLinks = state.ticketLinks.filter((pair) => !pair.includes(a) || !pair.includes(b))
  if (add) state.ticketLinks.push([a, b])
  for (const t of state.tickets) {
    const data = linked(state, t.id).map((id): Schemas['linked_object'] => {
      const ticket = ticketSummary(state, id)
      return { id, type: ticket ? 'ticket' : 'conversation', category: ticket?.category ?? null }
    })
    t.linked_objects = { type: 'list', data, total_count: data.length, has_more: false }
  }
  return undefined
}

function conversationLinks(state: State, key: string) {
  return linked(state, key).map((id) => {
    const ticket = ticketSummary(state, id)
    return { id, title: ticket?.title ?? find(state.conversations, id).title ?? '', ...(ticket && { ticket }) }
  })
}

function deskTicket(state: State, t: Ticket): Schemas['DeskTicket'] {
  const { type, number, state: current } = ticketSummary(state, t.id)!
  const links = conversationLinks(state, t.id)
  return { number, type, state: current, links, fields: t.ticket_attributes as Schemas['DeskTicket']['fields'], company: state.ticketCompanies.get(t.id) ?? null, changes: state.ticketChanges.get(t.id) ?? [] }
}

function recordChanges(state: State, chat: Conversation, ticket: Ticket, before: string | null, fields: Schemas['DeskTicket']['fields']) {
  const changes = state.ticketChanges.get(ticket.id) ?? []
  const part = (kind: string) => happened(state, chat, kind, null, fromAdmin('1')).conversation_parts.conversation_parts.at(-1)!.id!
  const current = ticket.ticket_attributes as Schemas['DeskTicket']['fields']
  for (const name of new Set([...Object.keys(fields), ...Object.keys(current)])) {
    const from = fields[name] ?? null
    const to = current[name] ?? null
    if (from !== to) changes.push({ part: part('ticket_field'), field: { name, from, to } })
  }
  const to = ticket.ticket_state!.id!
  if (before !== to) changes.push({ part: part('ticket_state'), state: { from: before, to } })
  state.ticketChanges.set(ticket.id, changes)
}

function createTicket(state: State, body: Schemas['create_ticket_request']) {
  if (body?.contacts?.length !== 1) throw new ApiError(400, 'Choose one contact.')
  const key = body.contacts[0]!
  let contact = state.contacts.find((c) => 'id' in key ? c.id === key.id : 'external_id' in key ? c.external_id === key.external_id : c.email === key.email)
  if (!contact && 'email' in key) {
    contact = newContact(state.nextId++, 'lead', null, key.email)
    state.contacts.push(contact)
  }
  if (!contact) throw notFound()
  const chat = blankConversation(state.nextId++, contact, '', '', null, 0, [])
  chat.source = { ...chat.source, body: '', author: fromAdmin('1'), delivered_as: 'admin_initiated' }
  chat.read = true
  chat.waiting_since = null
  if (body.conversation_to_link_id) {
    const target = find(state.conversations, body.conversation_to_link_id)
    if (internal(state, target.id) || find(state.ticketTypes, body.ticket_type_id).category === 'Customer') throw new ApiError(400, 'Choose a customer conversation.')
  }
  const ticket = makeTicket(state, chat, body.ticket_type_id, body.ticket_attributes, body.channel, true)
  if (body.company_id) state.ticketCompanies.set(chat.id, body.company_id)
  Object.assign(ticket, body.assignment, { created_at: body.created_at ?? now() })
  chat.created_at = ticket.created_at
  chat.admin_assignee_id = Number(ticket.admin_assignee_id) || null
  chat.team_assignee_id = Number(ticket.team_assignee_id) || null
  state.conversations.push(chat)
  if (body.conversation_to_link_id) link(state, ticket.id, body.conversation_to_link_id, true)
  return ticket
}

function updateTicket(state: State, id: string, body: Schemas['update_ticket_request']) {
  const ticket = find(state.tickets, id)
  const chat = find(state.conversations, ticket.id)
  const before = deskTicket(state, ticket)
  const states = ticket.ticket_type?.ticket_states?.data ?? []
  const next = states.find((s) => s?.id === body?.ticket_state_id)
  const resolved = next?.category === 'resolved'
  if (body?.is_shared !== undefined && body.is_shared !== ticket.is_shared || (body?.ticket_state_id && !next) || (resolved && body?.open) ||
    (body?.snoozed_until && (resolved || body.open === false))) throw new ApiError(400, 'Choose compatible ticket and conversation states.')
  if (ticket.ticket_state?.category === 'resolved' && (next || body?.open || body?.snoozed_until)) {
    ticket.ticket_state = next ?? states.find((s) => s?.category === 'in_progress')
    ticket.open = true
  }
  if (next) ticket.ticket_state = next
  if (resolved || body?.open !== undefined || body?.snoozed_until) {
    ticket.open = !resolved && !body?.snoozed_until && !!body?.open
    ticket.snoozed_until = body?.snoozed_until
    chat.snoozed_until = ticket.snoozed_until ?? null
  }
  ticket.ticket_attributes = merged(ticket.ticket_attributes, body?.ticket_attributes) as Schemas['ticket_custom_attributes']
  if (body.company_id !== undefined) state.ticketCompanies.set(id, body.company_id)
  recordChanges(state, chat, ticket, before.state, before.fields)
  ticket.updated_at = now()
  chat.open = ticket.open
  chat.state = ticket.snoozed_until ? 'snoozed' : ticket.open ? 'open' : 'closed'
  return ticket
}

function checkRequired(state: State, type: string, fields: Record<string, unknown>) {
  const wrong: Record<string, string> = {}
  for (const field of find(state.ticketTypes, type).fields) {
    const value = fields[field.name]
    if (field.required && !field.archived && (value == null || value === '')) wrong[field.id] = 'This field is required.'
  }
  if (Object.keys(wrong).length) throw new ApiError(400, 'Some fields need another value.', wrong)
}

export const handlers: Handlers = {
  getDeskTicket: ({ state, params }) => deskTicket(state, find(state.tickets, params.id)),
  makeDeskTicket: ({ state, params, body }) => {
    const chat = find(state.conversations, params.id)
    checkRequired(state, body.type, body.fields)
    return deskTicket(state, makeTicket(state, chat, body.type, body.fields))
  },
  addDeskTicket: ({ state, body }) => {
    if (body.channel && find(state.ticketTypes, body.type).category !== 'Customer') throw new ApiError(400, 'Internal tickets have no channel.')
    checkRequired(state, body.type, body.fields)
    const ticket = createTicket(state, { ticket_type_id: body.type, ticket_attributes: body.fields, contacts: [{ id: body.contact }], channel: body.channel === 'email' ? 'email' : undefined, conversation_to_link_id: body.link })
    return { id: ticket.id }
  },
  changeDeskTicket: ({ state, params, body }) => {
    if (body.fields) {
      const current = deskTicket(state, find(state.tickets, params.id))
      checkRequired(state, current.type, merged(current.fields, body.fields))
    }
    const t = updateTicket(state, params.id!, { ticket_state_id: body.state, ticket_attributes: body.fields, company_id: body.company })
    return deskTicket(state, t)
  },
  linkTicket: ({ state, params }) => link(state, params.id!, params.other!, true),
  unlinkTicket: ({ state, params }) => link(state, params.id!, params.other!, false),
  deleteTicket: ({ state, params }) => {
    const { id } = find(state.tickets, params.ticket_id)
    for (const other of linked(state, id)) link(state, id, other, false)
    state.tickets = state.tickets.filter((t) => t.id !== id)
    state.conversations = state.conversations.filter((c) => c.id !== id)
    return { id, object: 'ticket', deleted: true }
  },
  searchTickets: ({ state, query, body }) => {
    const filter = body?.query
    const tickets = state.tickets.filter((t) => {
      if (!filter || !('field' in filter)) return true
      const fields = { ...t, category: { Customer: 'request', 'Back-office': 'task', Tracker: 'tracker' }[t.category!], title: t.ticket_attributes?._default_title_, state: t.ticket_state?.category, ticket_type_id: t.ticket_type?.id }
      const value = fields[filter.field as keyof typeof fields]
      return filter.operator === '!=' ? value !== filter.value : value === filter.value
    })
    if (body?.pagination?.per_page) query.set('per_page', String(body.pagination.per_page))
    if (body?.pagination?.starting_after) query.set('starting_after', body.pagination.starting_after)
    const { shown, ...rest } = page(tickets.toReversed(), query)
    return { type: 'ticket.list', tickets: shown, ...rest }
  },
  replyTicket: ({ state, params, body }) => {
    const t = find(state.tickets, params.ticket_id)
    const c = find(state.conversations, t.id)
    if (!body || !('message_type' in body)) throw new ApiError(400, 'Choose a message type.')
    const kind = body.message_type
    if (!t.is_shared && kind !== 'note') throw new ApiError(400, 'Only notes are allowed.')
    const author = 'admin_id' in body ? fromAdmin(body.admin_id) : fromContact(find(state.contacts, c.contacts?.contacts?.[0]?.id))
    if ('cross_post' in body && body.cross_post) {
      if (kind !== 'note' || t.category !== 'Back-office') throw new ApiError(400, 'Only Back-office notes can be copied.')
      for (const id of linked(state, t.id)) happened(state, find(state.conversations, id), kind, body.body ?? null, author)
    }
    const p = happened(state, c, kind, body!.body ?? null, author).conversation_parts.conversation_parts.at(-1)!
    return { type: 'ticket_part', id: p.id, part_type: kind, body: p.body, created_at: p.created_at }
  },
  attachTagToTicket: ({ state, params, body }) => {
    const c = find(state.conversations, find(state.tickets, params.ticket_id).id)
    const tag = { type: 'tag', id: body!.id, name: 'Follow' }
    if (!c.tags!.tags!.some((one) => one.id === tag.id)) c.tags!.tags!.push(tag)
    return tag
  },
  detachTagFromTicket: ({ state, params }) => {
    const c = find(state.conversations, find(state.tickets, params.ticket_id).id)
    const tag = c.tags!.tags!.find((tag) => tag.id === params.tag_id)
    if (!tag) throw notFound()
    c.tags!.tags = c.tags!.tags!.filter((one) => one !== tag)
    return tag
  },
  convertConversationToTicket: ({ state, params, body }) => makeTicket(state, find(state.conversations, params.conversation_id), body!.ticket_type_id, body!.attributes),
  createTicket: ({ state, body }) => createTicket(state, body!),
  getTicket: ({ state, params }) => find(state.tickets, params.ticket_id),
  updateTicket: ({ state, params, body }) => updateTicket(state, params.ticket_id!, body!),
  ticketSettings: ({ state }) => ({ types: state.ticketTypes, states: state.ticketStates, hasMailbox: state.mailboxes.some(m => m.enabled && m.is_default) }),
  addTicketType: ({ state, body }) => saveType(state, body),
  changeTicketType: ({ state, params, body }) => saveType(state, body, params.id),
  addTicketState: ({ state, body }) => {
    const row: Schemas['DeskTicketState'] = { id: String(state.nextId++), name: null, customerName: null, category: 'submitted', archived: false, ...body }
    state.ticketStates.push(row)
    return row
  },
  changeTicketState: ({ state, body, params }) => Object.assign(find(state.ticketStates, params.id), body),
  listTicketStates: ({ state }) => ({ type: 'ticket_state.list', data: state.ticketStates.map(showTicketState) }),
  listTicketTypes: ({ state }) => ({ type: 'ticket_type.list', data: state.ticketTypes.map((t) => showType(state, t)) }),
  getTicketType: ({ state, params }) => showType(state, find(state.ticketTypes, params.ticket_type_id)),
  createTicketType: ({ state, body }) => showType(state, saveType(state, body ?? {})),
  updateTicketType: ({ state, params, body }) => showType(state, saveType(state, body ?? {}, params.ticket_type_id)),
  createTicketTypeAttribute: ({ state, params, body }) => {
    if (!body || body.data_type === 'files') throw new ApiError(400, 'Invalid field.')
    const field = ticketField(state, { name: body.name, description: body.description, kind: body.data_type,
      required: body.required_to_create, multiline: body.multiline, items: body.list_items?.split(',').map((text) => ({ text })) })
    find(state.ticketTypes, params.ticket_type_id).fields.push(field)
    return attribute(field)
  },
  updateTicketTypeAttribute: ({ state, params, body }) => {
    const field = find(find(state.ticketTypes, params.ticket_type_id).fields, params.attribute_id)
    field.name = body?.name ?? field.name
    field.required = body?.required_to_create ?? field.required
    field.archived = body?.archived ?? field.archived
    field.description = body?.description ?? field.description
    field.multiline = body?.multiline ?? field.multiline
    if (body?.list_items) field.items = body.list_items.split(',').map((text) =>
      field.items.find((i) => i.text === text) ?? { id: String(state.nextId++), text, archived: false })
    return attribute(field)
  },
  health: () => ({ status: 'ok' }),
  getSession: ({ state }) => ({ user: state.user }),
  signIn: ({ state, body }) => {
    if (body.email !== ada.email || body.password === 'wrong') throw new ApiError(401, 'The email address or password is wrong.')
    return { user: (state.user = ada) }
  },
  signOut: ({ state }) => {
    state.user = null
    return { url: '' }
  },
  listTokens: ({ state }) => ({ tokens: state.tokens }),
  createToken: ({ state, body }) => {
    const token = { id: String(state.nextId++), name: body.name, created: new Date().toISOString(), lastUsed: null }
    state.tokens.push(token)
    return { ...token, token: `greetwell_${token.id}` }
  },
  deleteToken: ({ state, params }) => {
    if (!state.tokens.some((t) => t.id === params.id)) throw notFound()
    state.tokens = state.tokens.filter((t) => t.id !== params.id)
    return undefined
  },
  getSignIn: () => ({ singleSignOn: false, name: '' }),
  startSingleSignOn: () => gone('/sign-in'),
  finishSingleSignOn: () => gone('/'),
  signedOut: () => gone('/sign-in'),

  identifyAdmin: () => ({ ...admins[0]!, avatar: { type: 'avatar', image_url: null }, email_verified: false, app: null }),
  listAdmins: () => ({ type: 'admin.list', admins }),
  retrieveAdmin: ({ params }) => find(admins, params.admin_id),

  setAwayAdmin: ({ params, body }) => Object.assign(find(admins, params.admin_id), body),
  listTeams: ({ state }) => ({ type: 'team.list', teams: state.teams }),
  retrieveTeam: ({ state, params }) => find(state.teams, params.team_id),
  addTeam: ({ state, body }) => {
    const team = { type: 'team', id: String(state.nextId++), ...teamOf(body) }
    state.teams.push(team)
    return team
  },
  changeTeam: ({ state, params, body }) => Object.assign(find(state.teams, params.id), teamOf(body)),
  listResponseTimes: ({ state }) => ({ standard: state.times.standard ?? null, teams: state.teams.map((team) => ({ id: team.id, name: team.name!, times: state.times[team.id] ?? null })) }),
  saveResponseTimes: ({ state, params, body }) => {
    if (params.team !== 'standard') find(state.teams, params.team)
    return (state.times[params.team!] = body)
  },
  deleteResponseTimes: ({ state, params }) => {
    if (!state.times[params.team!]) throw new ApiError(404, 'There are no such response times.')
    delete state.times[params.team!]
  },
  // The mock server counts every hour, and takes the time as UTC.
  tryResponseTimes: ({ body }) => {
    const due = (minutes: number | null) => (minutes === null ? null : Date.parse(`${body.at}Z`) / 1000 + minutes * 60)
    return { firstReply: due(body.firstReply), nextReply: due(body.nextReply), closing: due(body.closing) }
  },
  deleteTeam: ({ state, params }) => {
    const team = find(state.teams, params.id)
    state.teams = state.teams.filter((one) => one !== team)
    return undefined
  },

  listPeople: ({ state, query }) => ({ people: state.people.filter((p) => matches(query, p.name, p.email)).map((p) => showPerson(state, p)), next: null }),
  addPerson: ({ state, body: { password: _, ...body } }) => {
    if (state.people.some((p) => p.email === body.email)) throw taken()
    const person = { ...body, id: String(state.nextId++), active: true }
    state.people.push(person)
    return showPerson(state, person)
  },
  changePerson: ({ state, params, body: { password: _, ...body } }) => {
    const person = find(state.people, params.id)
    if (!(body.administrator && body.active) && !state.people.some((p) => p !== person && p.administrator && p.active)) throw taken()
    return showPerson(state, Object.assign(person, body))
  },
  listRoles: ({ state }) => ({ roles: state.roles.map((r) => showRole(state, r)) }),
  addRole: ({ state, body }) => {
    if (state.roles.some((r) => r.name.toLowerCase() === body.name.toLowerCase())) throw taken()
    const role = { ...body, id: String(state.nextId++), standard: false }
    state.roles.push(role)
    return showRole(state, role)
  },
  changeRole: ({ state, params, body }) => showRole(state, Object.assign(find(state.roles, params.id), body)),
  deleteRole: ({ state, params }) => {
    const role = find(state.roles, params.id)
    if (role.standard || state.people.some((p) => p.role === role.id)) throw taken()
    state.roles = state.roles.filter((r) => r !== role)
    return undefined
  },

  ListContacts: ({ state, query }) => {
    const { shown, ...rest } = page(state.contacts.filter((c) => !state.archived.has(c.id)), query)
    return { type: 'list', data: shown, ...rest }
  },
  ShowContact: ({ state, params }) => find(state.contacts, params.contact_id),
  ShowContactByExternalId: ({ state, params }) => {
    const found = state.contacts.find((c) => c.external_id === params.external_id)
    if (!found) throw notFound()
    return found
  },
  CreateContact: ({ state, body }) => {
    const contact = newContact(state.nextId++, body.role ?? 'user', null, '', { ...given(body), created_at: now(), updated_at: now() })
    refuseTwin(state, contact)
    state.contacts.push(contact)
    return contact
  },
  UpdateContact: ({ state, params, body }) => {
    const contact = find(state.contacts, params.contact_id)
    const before = { ...contact }
    // Null empties a field here.
    const emptied = Object.fromEntries(Object.entries(body).filter(([, value]) => value === null).map(([name]) => [name, name === 'email' ? '' : null]))
    Object.assign(contact, given(body), emptied, { custom_attributes: merged(before.custom_attributes, body.custom_attributes), updated_at: now() })
    try {
      refuseTwin(state, contact)
    } catch (error) {
      Object.assign(contact, before)
      throw error
    }
    return contact
  },
  /** Filters by person only. */
  listLog: ({ state, query }) => ({ entries: state.log.filter((e) => !query.get('person') || e.person?.id === query.get('person')), next: null }),
  getRetention: ({ state }) => ({ days: state.retention, starts: state.retention === null ? null : now() + 86400 }),
  changeRetention: ({ state, body }) => {
    state.retention = body.days
    return { days: body.days, starts: body.days === null ? null : now() + 86400 }
  },
  listWidgetSecrets: ({ state }) => ({ secrets: state.widgetSecrets }),
  createWidgetSecret: ({ state }) => {
    if (state.widgetSecrets.length >= 2) throw new ApiError(409, 'There are already two signing secrets.')
    const id = String(state.nextId++)
    state.widgetSecrets.push({ id, createdAt: new Date().toISOString(), createdBy: ada.id, usedAt: null })
    return { id, secret: `mock_widget_secret_${id}` }
  },
  deleteWidgetSecret: ({ state, params }) => {
    find(state.widgetSecrets, params.id)
    state.widgetSecrets = state.widgetSecrets.filter((s) => s.id !== params.id)
    return undefined
  },
  getWidgetSettings: ({ state }) => state.widget,
  changeWidgetSettings: ({ state, body }) => {
    state.widget = { ...body }
    return state.widget
  },
  getWidgetConfig: ({ state }) => {
    const { allowed_origins: _, ...pub } = state.widget
    return { ...pub, rtl_languages: ['he'] }
  },
  previewContactDeletion: ({ state, params }) => {
    const contact = find(state.contacts, params.id)
    const { chats, kept, removed } = deletion(state, contact.id)
    return { conversations: removed.length, shared: chats.length - removed.length - kept.length, keptTickets: kept.length }
  },
  DeleteContact: ({ state, params }) => {
    const contact = find(state.contacts, params.contact_id)
    forget(state, contact.id)
    return { ...short(contact), deleted: true }
  },
  ArchiveContact: ({ state, params }) => {
    const contact = find(state.contacts, params.contact_id)
    state.archived.add(contact.id)
    return { ...short(contact), archived: true }
  },
  UnarchiveContact: ({ state, params }) => {
    const contact = find(state.contacts, params.contact_id)
    state.archived.delete(contact.id)
    return { ...short(contact), archived: false }
  },
  BlockContact: ({ state, params }) => {
    const contact = find(state.contacts, params.contact_id)
    state.blocked.add(contact.id)
    return { ...short(contact), blocked: true }
  },
  blockAppContact: ({ state, params, body }) => {
    const contact = find(state.contacts, params.id)
    if (body.network !== undefined) {
      if (body.network !== networkMark(contact)) throw new ApiError(409, 'network_changed')
      const until = now() + 86400
      state.networks = state.networks.filter((group) => group.blocks[0]?.contact?.id !== contact.id)
      state.networks.unshift({ id: String(state.nextId++), until, blocks: [{ contact: { id: contact.id, name: contact.name ?? undefined }, by: state.user?.name ?? null, until }] })
    }
    state.blocked.add(contact.id)
    return undefined
  },
  listWidgetNetworks: ({ state }) => ({ hidden: false, networks: state.networks }),
  liftWidgetNetwork: ({ state, params }) => {
    const group = find(state.networks, params.id)
    state.networks = state.networks.filter((item) => item !== group)
    return undefined
  },
  unblockContact: ({ state, params }) => {
    state.blocked.delete(find(state.contacts, params.id).id)
    state.networks = state.networks.filter((group) => group.blocks[0]?.contact?.id !== params.id)
    return undefined
  },
  MergeContact: ({ state, body }) => {
    const [from, into] = [find(state.contacts, body.from), find(state.contacts, body.into)]
    if (from.role !== 'lead') throw new ApiError(400, 'Some fields need another value.', { from: 'It must be a lead.' })
    if (into.role !== 'user') throw new ApiError(400, 'Some fields need another value.', { into: 'It must be a user.' })
    for (const name of ['name', 'email', 'phone', 'owner_id'] as const) Object.assign(into, { [name]: into[name] || from[name] })
    for (const note of state.notes) if (note.contact.id === from.id) note.contact.id = into.id
    for (const company of companiesOf(state, from.id)) if (!companiesOf(state, into.id).includes(company)) state.links.push({ contact: into.id, company: company.id })
    for (const c of state.conversations) {
      for (const one of c.contacts?.contacts ?? []) if (one.id === from.id) Object.assign(one, short(into))
    }
    forget(state, from.id)
    return into
  },
  findContacts: ({ state, query }) => {
    const view = query.get('view')
    const found = state.contacts.map((c) => summary(state, c)).filter((c) => c.archived === (view === 'archived') && (view !== 'users' || c.role === 'user') && (view !== 'leads' || c.role === 'lead'))
    return { contacts: found.filter((c) => matches(query, c.name, c.email, c.phone)).reverse(), next: null }
  },
  getContactDetails: ({ state, params }) => {
    const contact = find(state.contacts, params.id)
    const { archived, blocked } = summary(state, contact)
    const privateTickets = state.tickets.some((t) => t.contacts?.contacts?.some((c) => c.id === contact.id)
      && (!t.is_shared || state.ticketCompanies.get(t.id) || state.ticketChanges.get(t.id)?.some((change) => change.field)))
    return { privateTickets, archived, blocked, network: networkMark(contact), duplicates: state.contacts.filter((c) => c !== contact && contact.email && c.email === contact.email).map((c) => summary(state, c)) }
  },

  // plugin.ts keeps the stream open.
  live: () => new Response('data: {"kind":"resync"}\n\n', { headers: { 'Content-Type': 'text/event-stream' } }),
  // One person uses the mock server, so nobody else is ever there.
  enter: () => ({ people: [] }),
  leave: () => undefined,

  listNotes: ({ state, params, query }) => {
    const contact = find(state.contacts, params.contact_id)
    const { shown, ...rest } = page(state.notes.filter((n) => n.contact.id === contact.id).reverse(), query)
    return { type: 'list', data: shown, ...rest }
  },
  createNote: ({ state, params, body }) => {
    const note = newNote(state.nextId++, find(state.contacts, params.contact_id).id, '', now(), admins.find((a) => a.id === String(body.admin_id)))
    note.body = body.body.startsWith('<') ? body.body : `<p>${body.body.replaceAll('\n\n', '</p><p>').replaceAll('\n', '<br>')}</p>`
    state.notes.push(note)
    return note
  },
  retrieveNote: ({ state, params }) => find(state.notes, params.note_id),

  listAllCompanies: ({ state, query }) => {
    const { shown, ...rest } = page(state.companies.map((c) => showCompany(state, c)), query)
    return { type: 'list', data: shown, ...rest }
  },
  RetrieveACompanyById: ({ state, params }) => showCompany(state, find(state.companies, params.company_id)),
  UpdateCompany: ({ state, params, body }) => {
    const { plan, custom_attributes, ...rest } = (body ?? {}) as Record<string, unknown>
    const company = find(state.companies, params.company_id)
    Object.assign(company, rest, { custom_attributes: merged(company.custom_attributes, custom_attributes), updated_at: now() })
    if (plan !== undefined) company.plan = plan ? { type: 'plan', id: String(plan), name: String(plan) } : {}
    return showCompany(state, company)
  },
  deleteCompany: ({ state, params }) => {
    const company = find(state.companies, params.company_id)
    state.companies = state.companies.filter((c) => c !== company)
    state.links = state.links.filter((l) => l.company !== company.id)
    return { id: company.id, object: 'company', deleted: true }
  },
  ListAttachedContacts: ({ state, params, query }) => {
    const { shown, ...rest } = page(peopleOf(state, find(state.companies, params.company_id).id), query)
    return { type: 'list', data: shown, ...rest }
  },
  listCompaniesForAContact: ({ state, params, query }) => {
    const { shown, total_count, pages } = page(companiesOf(state, find(state.contacts, params.contact_id).id), query)
    return { type: 'list', companies: shown.map((c) => showCompany(state, c)), total_count, pages: { ...pages, next: null } }
  },
  attachContactToACompany: ({ state, params, body }) => {
    const [contact, company] = [find(state.contacts, params.contact_id), find(state.companies, body.id)]
    if (!companiesOf(state, contact.id).includes(company)) state.links.push({ contact: contact.id, company: company.id })
    return showCompany(state, company)
  },
  detachContactFromACompany: ({ state, params }) => {
    const [contact, company] = [find(state.contacts, params.contact_id), find(state.companies, params.company_id)]
    state.links = state.links.filter((l) => l.contact !== contact.id || l.company !== company.id)
    return showCompany(state, company)
  },
  findCompanies: ({ state, query }) => ({
    companies: state.companies.filter((c) => matches(query, c.name, c.company_id)).map((c) => ({ id: c.id, companyId: c.company_id!, name: c.name ?? null, users: usersOf(state, c.id) })).reverse(),
    next: null,
  }),
  addCompany: ({ state, body }) => {
    const id = String(state.nextId++)
    const { companyId = id, name, plan, customAttributes, ...rest } = body
    if (state.companies.some((c) => c.company_id === companyId)) throw taken()
    state.companies.push({ ...newCompany(id, companyId, name), ...rest, custom_attributes: customAttributes ?? {}, ...(plan && { plan: { type: 'plan', id: plan, name: plan } }) } as Company)
    return { id, companyId, name, users: 0 }
  },

  listInbox: ({ state, query }) => {
    const get = (name: string, other: string) => query.get(name) ?? other
    return { conversations: inView(state, { ticket: query.get('ticket') ?? '', ticketType: query.get('ticketType') ?? '', ticketState: query.get('ticketState') ?? '', state: get('state', 'open'), assignee: get('assignee', 'any'), team: get('team', 'any'), sort: get('sort', 'newest'), mentioned: get('mentioned', '') === 'true' }), next: null }
  },
  /** Finds beginnings of words in the messages. The server also looks at names, titles and files. */
  findConversations: ({ state, query }) => {
    const get = (name: string) => query.get(name) ?? 'any'
    const words = (query.get('q') ?? '').toLowerCase().match(/[\p{L}\p{N}]+/gu) ?? []
    const has = (text: string, word: string) => (text.toLowerCase().match(/[\p{L}\p{N}]+/gu) ?? []).some((one) => one.startsWith(word))
    const found = inView(state, { ticket: query.get('ticket') ?? '', ticketType: query.get('ticketType') ?? '', ticketState: query.get('ticketState') ?? '', state: get('state'), assignee: get('assignee'), team: get('team'), sort: 'newest' }).flatMap((item) => {
      const c = find(state.conversations, item.id)
      const parts = [{ ...c.source, part_type: 'source' }, ...c.conversation_parts.conversation_parts].map((p) => ({ part: p.id!, note: p.part_type === 'note', text: (p.body ?? '').replace(/<[^>]+>/g, '') }))
      const ticket = state.tickets.find((t) => t.id === c.id)
      if (ticket) parts.push({ part: '', note: true, text: [ticket.ticket_id, ...Object.values(ticket.ticket_attributes ?? {})].join(' ') })
      const last = parts.findLast((p) => words.some((w) => has(p.text, w)))
      if (!words.length || !last || !words.every((w) => parts.some((p) => has(p.text, w)))) return []
      const pieces = last.text.split(/([\p{L}\p{N}]+)/u).filter(Boolean).map((text) => ({ text, marked: words.some((w) => has(text, w)) }))
      return [{ ...item, found: last.part ? { part: last.part, note: last.note, pieces } : null }]
    })
    return { conversations: found, next: null }
  },
  getInboxItem: ({ state, params }) => ({ ...inboxItem(find(state.conversations, params.id), state.contacts, state.teams, state.mentions, state.notices, ticketSummary(state, params.id!)), links: conversationLinks(state, params.id!) }),
  listInboxViews: ({ state }) => {
    const open = (assignee: string, team: string) => inView(state, { state: 'open', assignee, team, sort: 'newest' }).length
    const unseen = (wanted: string) => state.conversations.filter((c) => c.state === wanted && state.mentions.some((m) => m.conversation === c.id && m.person === '1' && !m.seen)).length
    return {
      mentions: { open: unseen('open'), snoozed: unseen('snoozed'), closed: unseen('closed') },
      mine: open('me', 'any'), myTeams: open('any', 'mine'), unassigned: open('none', 'any'), all: open('any', 'any'),
      teams: state.teams.filter((team) => team.admin_ids?.includes(1)).map((team) => ({ id: team.id, name: team.name!, open: open('any', team.id) })),
      saved: state.views.map((v) => showView(state, v)),
      tags: [],
    }
  },
  addInboxView: ({ state, body }) => {
    if (state.views.some((v) => v.name === body.name)) throw taken()
    const view = { id: String(state.nextId++), ...body }
    state.views.push(view)
    return showView(state, view)
  },
  changeInboxView: ({ state, params, body }) => showView(state, Object.assign(find(state.views, params.id), body)),
  deleteInboxView: ({ state, params }) => {
    const view = find(state.views, params.id)
    state.views = state.views.filter((one) => one !== view)
    return undefined
  },

  listColleagues: () => ({ colleagues: admins.slice(1).map(({ id, name, email }) => ({ id, name, email })) }),
  addInboxReply: ({ state, params, body }) => {
    const conversation = find(state.conversations, params.id)
    if (internal(state, conversation.id)) throw new ApiError(400, 'Only notes are allowed.')
    const item = inboxItem(conversation, state.contacts, state.teams, state.mentions, state.notices, ticketSummary(state, params.id!))
    if (body.goes !== item.goes) return Response.json({ error: { code: 'goes_elsewhere', message: 'The reply destination changed.' } }, { status: 409 })
    if (!body.text.trim() && !body.files?.length) throw new ApiError(400, 'Write a reply or attach a file.')
    if (body.ticketState !== undefined) {
      if (!body.ticketState || !item.ticket) throw new ApiError(400, 'Choose a state of this type.')
      updateTicket(state, conversation.id, { ticket_state_id: body.ticketState })
    }
    Object.assign(conversation, { waiting_since: null, read: true })
    const text = body.text.replace(/[&<>]/g, (c) => `&#${c.charCodeAt(0)};`).replaceAll('\n\n', '</p><p>').replaceAll('\n', '<br>')
    const { id } = happened(state, conversation, 'comment', `<p>${text}</p>`, fromAdmin('1')).conversation_parts.conversation_parts.at(-1)!
    return { id: id! }
  },
  addInboxNote: ({ state, params, body }) => {
    const conversation = find(state.conversations, params.id)
    const text = body.text.replace(/[&<>]/g, (c) => `&#${c.charCodeAt(0)};`).replaceAll('\n\n', '</p><p>').replaceAll('\n', '<br>')
    const { id } = happened(state, conversation, 'note', `<p>${text}</p>`, fromAdmin('1')).conversation_parts.conversation_parts.at(-1)!
    for (const person of new Set(body.mentions)) state.mentions.push({ conversation: conversation.id, part: id!, person, name: find(admins, person).name, seen: false })
    return { id: id! }
  },
  listNotifications: ({ state, query }) => ({ notifications: state.notices.filter((n) => query.get('unread') !== 'true' || !n.read), next: null }),
  countNotifications: ({ state }) => ({ unread: state.notices.filter((n) => !n.read).length }),
  markNotification: ({ state, params, body }) => {
    find(state.notices, params.id).read = body.read
    return undefined
  },
  readNotifications: ({ state, body }) => {
    const { at } = find(state.notices, body.upTo)
    for (const n of state.notices) if (n.at <= at) n.read = true
    return undefined
  },
  getNotificationSettings: ({ state }) => state.noticeSettings,
  changeNotificationSettings: ({ state, body }) => {
    const { choices, ...rest } = body
    Object.assign(state.noticeSettings, rest)
    return Object.assign(state.noticeSettings, { choices: { ...state.noticeSettings.choices, ...choices } })
  },
  seeConversation: ({ state, params }) => {
    for (const n of state.notices) if (n.conversation === params.id) n.read = true
    for (const m of state.mentions) if (m.conversation === find(state.conversations, params.id).id && m.person === '1') m.seen = true
    return undefined
  },
  listSavedReplies: ({ state, query }) => ({
    replies: state.replies.filter((r) => (query.get('kind') ?? (r.shared ? 'shared' : 'private')) === (r.shared ? 'shared' : 'private') && matches(query, r.name, r.text)).toSorted((a, b) => a.name.localeCompare(b.name)),
    next: null,
  }),
  addSavedReply: ({ state, body }) => {
    if (state.replies.some((r) => r.shared === body.shared && r.name.toLowerCase() === body.name.toLowerCase())) throw taken()
    const reply = { ...body, id: String(state.nextId++), updatedAt: now() }
    state.replies.push(reply)
    return reply
  },
  changeSavedReply: ({ state, params, body }) => Object.assign(find(state.replies, params.id), body, { updatedAt: now() }),
  deleteSavedReply: ({ state, params }) => {
    const reply = find(state.replies, params.id)
    state.replies = state.replies.filter((r) => r !== reply)
    return undefined
  },
  fillSavedReply: ({ state, params }) => {
    const contact = state.contacts.find((c) => c.id === find(state.conversations, params.id).contacts?.contacts?.[0]?.id)
    const values: Record<string, string | null | undefined> = {
      'user.name': contact?.name, 'user.first_name': contact?.name?.split(' ')[0], 'user.email': contact?.email, 'user.phone': contact?.phone,
      'company.name': contact && companiesOf(state, contact.id)[0]?.name, 'teammate.name': ada.name, 'teammate.first_name': ada.name.split(' ')[0],
    }
    const missing = new Set<string>()
    const text = find(state.replies, params.reply).text.replace(/\{\{([\w.]+)(?:\|fallback:"([^"]*)")?\}\}/g, (found, name: string, fallback?: string) => {
      const value = values[name] || fallback
      if (value === undefined || value === null) missing.add(found)
      return value ?? found
    })
    return { text, missing: [...missing] }
  },

  listConversations: ({ state, query }) => {
    const { shown, ...rest } = page(state.conversations.filter((c) => !internal(state, c.id)).toSorted((a, b) => b.updated_at! - a.updated_at!), query)
    // Without the parts, so also without the notes.
    return { type: 'conversation.list', conversations: shown.map(({ conversation_parts: _, ...item }) => item), ...rest }
  },
  retrieveConversation: ({ state, params }) => find(state.conversations, params.conversation_id),
  replyConversation: ({ state, params, body }) => {
    const conversation = find(state.conversations, params.conversation_id)
    if (internal(state, conversation.id) && body.message_type !== 'note') throw new ApiError(400, 'Only notes are allowed.')
    if (body.type === 'admin') {
      if (body.message_type !== 'note') Object.assign(conversation, { waiting_since: null, read: true })
      return happened(state, conversation, body.message_type, body.body ?? null, fromAdmin(String(body.admin_id)))
    }
    const opens = conversation.state !== 'open'
    Object.assign(conversation, { state: 'open', open: true, snoozed_until: null, read: false, waiting_since: conversation.waiting_since ?? now() })
    return happened(state, conversation, opens ? 'open' : body.message_type, body.body ?? null, fromContact(find(state.contacts, conversation.contacts?.contacts?.[0]?.id)))
  },
  manageConversation: ({ state, params, body }) => {
    const conversation = find(state.conversations, params.conversation_id)
    const author = fromAdmin(String(body.admin_id))
    const become = (to: 'open' | 'closed' | 'snoozed', until: number | null = null) => Object.assign(conversation, { state: to, open: to === 'open', snoozed_until: until })
    if (body.message_type === 'close') {
      become('closed').waiting_since = null
      return happened(state, conversation, 'close', body.body ?? null, author)
    }
    if (body.message_type === 'snoozed') become('snoozed', body.snoozed_until)
    else if (body.message_type === 'open') become('open')
    else {
      const reopens = conversation.state !== 'open'
      const id = Number(body.assignee_id)
      const type = body.type === 'team' ? 'team' : 'admin'
      conversation[type === 'team' ? 'team_assignee_id' : 'admin_assignee_id'] = id || null
      if (id) become('open')
      const part = happened(state, conversation, id && reopens ? 'assign_and_reopen' : 'assignment', body.body ?? null, author).conversation_parts.conversation_parts.at(-1)!
      part.assigned_to = id ? { type, id: String(id) } : { type: 'nobody_admin', id: null }
      return conversation
    }
    return happened(state, conversation, body.message_type, null, author)
  },
  lisDataAttributes: ({ query }) => ({
    type: 'list',
    data: ([
      { model: 'contact', name: 'bicycle', label: 'Bicycle', data_type: 'string' },
      { model: 'company', name: 'partner', label: 'Partner', data_type: 'boolean' },
    ] as const).filter((a) => !query.get('model') || a.model === query.get('model')).map((a, i) => ({ type: 'data_attribute' as const, id: i + 1, full_name: `custom_attributes.${a.name}`, custom: true, archived: false, api_writable: true, ui_writable: true, messenger_writable: false, ...a })) as unknown as Schemas['data_attribute'][],
  }),
  updateConversation: ({ state, params, body }) => {
    const conversation = find(state.conversations, params.conversation_id)
    if (body?.read !== undefined) conversation.read = body.read
    if (body?.title !== undefined) conversation.title = body.title
    if (body?.custom_attributes) conversation.custom_attributes = merged(conversation.custom_attributes, body.custom_attributes) as typeof conversation.custom_attributes
    return conversation
  },
  deleteConversation: ({ state, params }) => {
    const { id } = find(state.conversations, params.conversation_id)
    state.conversations = state.conversations.filter((c) => c.id !== id)
    return { id, object: 'conversation', deleted: true }
  },

  // Help center (H1)
  listHelpCenters: ({ state }) => ({
    type: 'list',
    data: [{
      id: state.helpCenter.id, workspace_id: 'greetwell', created_at: state.helpCenter.updatedAt, updated_at: state.helpCenter.updatedAt,
      identifier: state.helpCenter.identifier, website_turned_on: state.helpCenter.websiteTurnedOn, display_name: state.helpCenter.displayName,
      url: state.helpCenter.url, custom_domain: null,
    }],
  }),
  retrieveHelpCenter: ({ state, params }) => {
    if (params.help_center_id !== state.helpCenter.id) throw notFound()
    return {
      id: state.helpCenter.id, workspace_id: 'greetwell', created_at: state.helpCenter.updatedAt, updated_at: state.helpCenter.updatedAt,
      identifier: state.helpCenter.identifier, website_turned_on: state.helpCenter.websiteTurnedOn, display_name: state.helpCenter.displayName,
      url: state.helpCenter.url, custom_domain: null,
    }
  },
  listAllCollections: ({ state, query }) => {
    const { shown, ...rest } = page(state.helpCollections, query)
    return {
      type: 'list',
      data: shown.map((c) => ({
        id: c.id, workspace_id: 'greetwell', name: c.name, description: c.description || null,
        created_at: c.createdAt, updated_at: c.updatedAt, url: c.url, icon: null, order: c.position,
        default_locale: 'en', translated_content: null, parent_id: c.parentId, help_center_id: 1,
      })),
      ...rest,
    }
  },
  createCollection: ({ state, body }) => {
    const id = String(state.nextId++)
    const slug = (body.name ?? 'collection').toLowerCase().replace(/[^a-z0-9]+/g, '-')
    const c: Schemas['HelpCollection'] = {
      id, name: body.name ?? 'Collection', description: body.description ?? '', slug,
      parentId: body.parent_id ?? null, position: state.helpCollections.length,
      publishedCount: 0, articleCount: 0, url: `http://localhost/help/collections/${slug}`,
      createdAt: now(), updatedAt: now(),
    }
    state.helpCollections.push(c)
    return {
      id: c.id, workspace_id: 'greetwell', name: c.name, description: c.description || null,
      created_at: c.createdAt, updated_at: c.updatedAt, url: c.url, icon: null, order: c.position,
      default_locale: 'en', translated_content: null, parent_id: c.parentId, help_center_id: 1,
    }
  },
  retrieveCollection: ({ state, params }) => {
    const c = find(state.helpCollections, params.collection_id)
    return {
      id: c.id, workspace_id: 'greetwell', name: c.name, description: c.description || null,
      created_at: c.createdAt, updated_at: c.updatedAt, url: c.url, icon: null, order: c.position,
      default_locale: 'en', translated_content: null, parent_id: c.parentId, help_center_id: 1,
    }
  },
  updateCollection: ({ state, params, body }) => {
    const c = find(state.helpCollections, params.collection_id)
    if (body.name) c.name = body.name
    if (body.description !== undefined) c.description = body.description
    if (body.parent_id !== undefined) c.parentId = body.parent_id
    c.updatedAt = now()
    return {
      id: c.id, workspace_id: 'greetwell', name: c.name, description: c.description || null,
      created_at: c.createdAt, updated_at: c.updatedAt, url: c.url, icon: null, order: c.position,
      default_locale: 'en', translated_content: null, parent_id: c.parentId, help_center_id: 1,
    }
  },
  deleteCollection: ({ state, params }) => {
    const { id } = find(state.helpCollections, params.collection_id)
    state.helpCollections = state.helpCollections.filter((c) => c.id !== id)
    return { id, object: 'collection', deleted: true }
  },
  listArticles: ({ state, query }) => {
    const { shown, ...rest } = page(state.helpArticles, query)
    return {
      type: 'list',
      data: shown.map((a) => ({
        type: 'article' as const, id: a.id, workspace_id: 'greetwell', title: a.title, description: a.description || null,
        body: a.bodyHtml || null, author_id: Number(a.authorId), state: a.state, created_at: a.createdAt, updated_at: a.updatedAt,
        url: a.url, parent_id: a.collectionId ? Number(a.collectionId) : null, parent_ids: a.collectionId ? [Number(a.collectionId)] : [],
        parent_type: a.collectionId ? 'collection' : null, default_locale: 'en', translated_content: null,
      })),
      ...rest,
    }
  },
  createArticle: ({ state, body }) => {
    const id = String(state.nextId++)
    const title = body?.title ?? 'Untitled'
    const slug = title.toLowerCase().replace(/[^a-z0-9]+/g, '-')
    const st = body?.state ?? 'draft'
    const a: Schemas['HelpArticle'] = {
      id, title, slug, description: body?.description ?? '', bodyHtml: body?.body ?? '', state: st,
      collectionId: body?.parent_id ? String(body.parent_id) : null, collectionName: null,
      authorId: String(body?.author_id ?? 1), authorName: 'Ada Bello', position: state.helpArticles.length,
      url: st === 'published' ? `http://localhost/help/articles/${slug}` : null,
      publishedAt: st === 'published' ? now() : null, createdAt: now(), updatedAt: now(),
    }
    state.helpArticles.push(a)
    return {
      type: 'article' as const, id: a.id, workspace_id: 'greetwell', title: a.title, description: a.description || null,
      body: a.bodyHtml || null, author_id: Number(a.authorId), state: a.state, created_at: a.createdAt, updated_at: a.updatedAt,
      url: a.url, parent_id: a.collectionId ? Number(a.collectionId) : null, parent_ids: a.collectionId ? [Number(a.collectionId)] : [],
      parent_type: a.collectionId ? 'collection' : null, default_locale: 'en', translated_content: null, statistics: null,
    }
  },
  retrieveArticle: ({ state, params }) => {
    const a = find(state.helpArticles, params.article_id)
    return {
      type: 'article' as const, id: a.id, workspace_id: 'greetwell', title: a.title, description: a.description || null,
      body: a.bodyHtml || null, author_id: Number(a.authorId), state: a.state, created_at: a.createdAt, updated_at: a.updatedAt,
      url: a.url, parent_id: a.collectionId ? Number(a.collectionId) : null, parent_ids: a.collectionId ? [Number(a.collectionId)] : [],
      parent_type: a.collectionId ? 'collection' : null, default_locale: 'en', translated_content: null, statistics: null,
    }
  },
  updateArticle: ({ state, params, body }) => {
    const a = find(state.helpArticles, params.article_id)
    if (body?.title) a.title = body.title
    if (body?.description !== undefined) a.description = body.description
    if (body?.body !== undefined) a.bodyHtml = body.body
    if (body?.state) a.state = body.state
    a.updatedAt = now()
    return {
      type: 'article' as const, id: a.id, workspace_id: 'greetwell', title: a.title, description: a.description || null,
      body: a.bodyHtml || null, author_id: Number(a.authorId), state: a.state, created_at: a.createdAt, updated_at: a.updatedAt,
      url: a.url, parent_id: a.collectionId ? Number(a.collectionId) : null, parent_ids: a.collectionId ? [Number(a.collectionId)] : [],
      parent_type: a.collectionId ? 'collection' : null, default_locale: 'en', translated_content: null, statistics: null,
    }
  },
  deleteArticle: ({ state, params }) => {
    const { id } = find(state.helpArticles, params.article_id)
    state.helpArticles = state.helpArticles.filter((a) => a.id !== id)
    return { id, object: 'article', deleted: true }
  },
  searchArticles: ({ state, query }) => {
    const phrase = (query.get('phrase') ?? '').toLowerCase()
    const st = query.get('state')
    const found = state.helpArticles.filter((a) => (!st || a.state === st) && (!phrase || `${a.title} ${a.description} ${a.bodyHtml}`.toLowerCase().includes(phrase)))
    const { shown, ...rest } = page(found, query)
    return {
      type: 'list',
      data: {
        articles: shown.map((a) => ({
          type: 'article' as const, id: a.id, workspace_id: 'greetwell', title: a.title, description: a.description || null,
          body: a.bodyHtml || null, author_id: Number(a.authorId), state: a.state, created_at: a.createdAt, updated_at: a.updatedAt,
          url: a.url, parent_id: a.collectionId ? Number(a.collectionId) : null, parent_ids: a.collectionId ? [Number(a.collectionId)] : [],
          parent_type: a.collectionId ? 'collection' : null, default_locale: 'en', translated_content: null, statistics: null,
        })),
      },
      ...rest,
    }
  },
  widgetSearchHelp: ({ state, query }) => {
    if (!state.helpCenter.websiteTurnedOn) return { articles: [] }
    const q = (query.get('q') ?? '').toLowerCase()
    const articles = state.helpArticles
      .filter((a) => a.state === 'published' && (!q || `${a.title} ${a.description} ${a.bodyHtml}`.toLowerCase().includes(q)))
      .map((a) => ({ id: a.id, title: a.title, description: a.description, slug: a.slug, url: a.url ?? '', collectionName: a.collectionName, snippet: a.description }))
    return { articles }
  },
  getHelpCenter: ({ state }) => state.helpCenter,
  updateHelpCenter: ({ state, body }) => {
    state.helpCenter = { ...state.helpCenter, displayName: body.displayName, websiteTurnedOn: body.websiteTurnedOn, updatedAt: now() }
    return state.helpCenter
  },
  listHelpCollections: ({ state }) => ({ collections: state.helpCollections }),
  addHelpCollection: ({ state, body }) => {
    const id = String(state.nextId++)
    const slug = body.name.toLowerCase().replace(/[^a-z0-9]+/g, '-')
    const c: Schemas['HelpCollection'] = {
      id, name: body.name, description: body.description ?? '', slug, parentId: body.parentId ?? null,
      position: state.helpCollections.length, publishedCount: 0, articleCount: 0,
      url: `http://localhost/help/collections/${slug}`, createdAt: now(), updatedAt: now(),
    }
    state.helpCollections.push(c)
    return c
  },
  changeHelpCollection: ({ state, params, body }) => {
    const c = find(state.helpCollections, params.id)
    Object.assign(c, { name: body.name, description: body.description ?? c.description, parentId: body.parentId ?? null, updatedAt: now() })
    return c
  },
  deleteHelpCollection: ({ state, params }) => {
    const { id } = find(state.helpCollections, params.id)
    state.helpCollections = state.helpCollections.filter((c) => c.id !== id)
    return undefined
  },
  orderHelpCollections: ({ state, body }) => {
    const byId = new Map(state.helpCollections.map((c) => [c.id, c]))
    state.helpCollections = body.ids.map((id, pos) => ({ ...byId.get(id)!, position: pos })).filter(Boolean)
    return undefined
  },
  listHelpArticles: ({ state, query }) => {
    const st = query.get('state')
    const cid = query.get('collectionId')
    const found = state.helpArticles.filter((a) =>
      (!st || a.state === st)
      && (!cid || (cid === 'none' ? a.collectionId === null : a.collectionId === cid))
      && matches(query, a.title, a.description, a.bodyHtml))
    return { articles: found, next: null }
  },
  addHelpArticle: ({ state, body }) => {
    const id = String(state.nextId++)
    const slug = body.title.toLowerCase().replace(/[^a-z0-9]+/g, '-')
    const st = body.state ?? 'draft'
    const coll = state.helpCollections.find((c) => c.id === body.collectionId)
    const a: Schemas['HelpArticle'] = {
      id, title: body.title, slug, description: body.description ?? '', bodyHtml: body.bodyHtml ?? '', state: st,
      collectionId: body.collectionId ?? null, collectionName: coll?.name ?? null,
      authorId: '1', authorName: 'Ada Bello', position: state.helpArticles.length,
      url: st === 'published' ? `http://localhost/help/articles/${slug}` : null,
      publishedAt: st === 'published' ? now() : null, createdAt: now(), updatedAt: now(),
    }
    state.helpArticles.push(a)
    return a
  },
  getHelpArticle: ({ state, params }) => find(state.helpArticles, params.id),
  changeHelpArticle: ({ state, params, body }) => {
    const a = find(state.helpArticles, params.id)
    const coll = state.helpCollections.find((c) => c.id === body.collectionId)
    const st = body.state ?? a.state
    Object.assign(a, {
      title: body.title, description: body.description ?? a.description, bodyHtml: body.bodyHtml ?? a.bodyHtml,
      state: st, ...(body.collectionId !== undefined && { collectionId: body.collectionId, collectionName: coll?.name ?? null }),
      url: st === 'published' ? `http://localhost/help/articles/${a.slug}` : null, updatedAt: now(),
    })
    return a
  },
  deleteHelpArticle: ({ state, params }) => {
    const { id } = find(state.helpArticles, params.id)
    state.helpArticles = state.helpArticles.filter((a) => a.id !== id)
    return undefined
  },
  orderHelpArticles: ({ state, body }) => {
    const byId = new Map(state.helpArticles.map((a) => [a.id, a]))
    state.helpArticles = body.ids.map((id, pos) => ({ ...byId.get(id)!, position: pos })).filter(Boolean)
    return undefined
  },

  listMailboxes: ({ state }) => ({ mailboxes: state.mailboxes }),
  createMailbox: ({ state, body }) => {
    const ts = now()
    if (body.is_default) state.mailboxes.forEach((m) => { m.is_default = false })
    const mb: Schemas['Mailbox'] = {
      check: null,
      id: String(state.nextId++),
      name: body.name,
      address: body.address.toLowerCase(),
      reply_domain: (body.reply_domain ?? '').toLowerCase(),
      enabled: body.enabled ?? true,
      is_default: body.is_default ?? false,
      handoff_delay_seconds: body.handoff_delay_seconds ?? 120,
      created_at: ts,
      updated_at: ts,
    }
    state.mailboxes.push(mb)
    return { ...mb, ingest_token: `gw_in_mock_${mb.id}` }
  },
  updateMailbox: ({ state, params, body }) => {
    const mb = find(state.mailboxes, params.id)
    if (body.is_default) state.mailboxes.forEach((m) => { if (m.id !== mb.id) m.is_default = false })
    if (mb.address !== body.address.toLowerCase() || mb.reply_domain !== (body.reply_domain ?? '').toLowerCase()) mb.check = null
    Object.assign(mb, {
      name: body.name,
      address: body.address.toLowerCase(),
      reply_domain: (body.reply_domain ?? '').toLowerCase(),
      ...(body.enabled !== undefined && { enabled: body.enabled }),
      ...(body.is_default !== undefined && { is_default: body.is_default }),
      ...(body.handoff_delay_seconds !== undefined && { handoff_delay_seconds: body.handoff_delay_seconds }),
      updated_at: now(),
    })
    return mb
  },
  deleteMailbox: ({ state, params }) => {
    const mb = find(state.mailboxes, params.id)
    state.mailboxes = state.mailboxes.filter((m) => m.id !== mb.id)
    return undefined
  },
  checkMailbox: ({ state, params }) => {
    const mb = find(state.mailboxes, params.id)
    const started_at = now()
    if (mb.check && started_at - mb.check.started_at < 60) throw new ApiError(429, 'Wait a minute before checking this mailbox again.')
    const domain = mb.address.split('@')[1]!
    mb.check = {
      started_at,
      result: mb.enabled ? 'ready' : 'incomplete',
      letter: { state: mb.enabled ? 'arrived' : 'not_sent', reason: mb.enabled ? '' : 'disabled', detail: '' },
      signature: { state: mb.enabled ? 'ok' : 'pending', domain: mb.enabled ? domain : '', detail: '' },
      spf: { state: 'missing', name: domain, found: '' },
      dmarc: { state: 'ok', name: '_dmarc.' + domain, found: 'v=DMARC1; p=reject', policy: 'reject' },
      mx: { state: 'ok', name: mb.reply_domain || domain, found: '10 mx.example.com.' },
    }
    return mb
  },
  rotateMailboxToken: ({ state, params }) => {
    const mb = find(state.mailboxes, params.id)
    return { ...mb, ingest_token: `gw_in_rotated_${mb.id}` }
  },
  listIgnoredEmails: ({ state, query }) => {
    const reason = query.get('reason')
    const mailboxID = query.get('mailbox_id')
    const items = state.ignoredEmails.filter((item) => (!reason || item.reason === reason) && (!mailboxID || item.mailbox_id === mailboxID))
    return { ignored_emails: items, next: null }
  },
  ingestMailboxEmail: ({ state, params }) => {
    find(state.mailboxes, params.id)
    return { status: 'created', conversation_id: '101', part_id: '1011' }
  },
}
