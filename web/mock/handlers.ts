// What the mock server knows by itself. Types come from the contract. Every other
// operation gets an answer made from its schema, in sample.ts.
import type { OperationId, Reply, RequestBody } from './contract.ts'
import { ada, admins, fromAdmin, fromContact, newContact, newPart, type State } from './data.ts'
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

export const handlers: Handlers = {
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

  identifyAdmin: () => ({ ...admins[0]!, avatar: { type: 'avatar', image_url: null }, email_verified: true, app: null }),
  listAdmins: () => ({ type: 'admin.list', admins }),
  retrieveAdmin: ({ params }) => find(admins, params.admin_id),

  ListContacts: ({ state, query }) => {
    const { shown, ...rest } = page(state.contacts, query)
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
    state.contacts.push(contact)
    return contact
  },
  UpdateContact: ({ state, params, body }) => Object.assign(find(state.contacts, params.contact_id), given(body), { updated_at: now() }),
  DeleteContact: ({ state, params }) => {
    const contact = find(state.contacts, params.contact_id)
    state.contacts = state.contacts.filter((c) => c !== contact)
    return { type: 'contact', id: contact.id, external_id: contact.external_id, deleted: true }
  },

  listAllCompanies: ({ state, query }) => {
    const { shown, ...rest } = page(state.companies, query)
    return { type: 'list', data: shown, ...rest }
  },
  RetrieveACompanyById: ({ state, params }) => find(state.companies, params.company_id),

  listConversations: ({ state, query }) => {
    const { shown, ...rest } = page(state.conversations.toSorted((a, b) => b.updated_at! - a.updated_at!), query)
    // Without the parts, so also without the notes.
    return { type: 'conversation.list', conversations: shown.map(({ conversation_parts: _, ...item }) => item), ...rest }
  },
  retrieveConversation: ({ state, params }) => find(state.conversations, params.conversation_id),
  replyConversation: ({ state, params, body }) => {
    const conversation = find(state.conversations, params.conversation_id)
    const author = body.type === 'admin' ? fromAdmin(body.admin_id) : fromContact(find(state.contacts, conversation.contacts?.contacts?.[0]?.id))
    conversation.conversation_parts.conversation_parts.push(newPart(state.nextId++, body.message_type, body.body ?? null, author, now()))
    conversation.conversation_parts.total_count = conversation.conversation_parts.conversation_parts.length
    conversation.updated_at = now()
    return conversation
  },
}
