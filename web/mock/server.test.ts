// @vitest-environment node
import { beforeEach, describe, expect, it } from 'vitest'
import { operationList, type OperationId } from './contract.ts'
import { ada, contactId } from './data.ts'
import { sample, type Schema } from './sample.ts'
import { ajv, createMockServer, described, pointer } from './server.ts'

let handle: ReturnType<typeof createMockServer>
beforeEach(() => {
  handle = createMockServer()
})
async function call(method: string, path: string, body?: unknown) {
  const response = await handle(new Request(`http://localhost${path}`, { method, ...(body !== undefined && { body: JSON.stringify(body) }) }))
  const text = await response.text()
  const type = response.headers.get('Content-Type')
  return { status: response.status, type, body: text && type === 'application/json' ? JSON.parse(text) : text }
}

const own = '/api/greetwell/1'
/** Requests that the contract alone can't make up. */
const examples: Partial<Record<OperationId, { path?: Record<string, string>; body?: unknown; before?: [string, string, unknown] }>> = {
  addDeskTicket: { body: { type: '1000', contact: contactId(1), fields: { _default_title_: 'Check' } } },
  makeDeskTicket: { path: { id: '101' }, body: { type: '1000', fields: { _default_title_: 'Check' } } },
  getDeskTicket: { path: { id: '101' } },
  changeDeskTicket: { path: { id: '101' }, body: { state: '2' } },
  linkTicket: { path: { id: '1003', other: '101' } },
  unlinkTicket: { path: { id: '101', other: '1003' } },
  replyTicket: { path: { ticket_id: '101' }, body: { type: 'admin', admin_id: '1', message_type: 'note', body: 'Check' } },
  deleteTicket: { path: { ticket_id: '101' } },
  attachTagToTicket: { path: { ticket_id: '101' }, body: { id: '1', admin_id: '1' } },
  detachTagFromTicket: { path: { ticket_id: '101', tag_id: '1' } },
  searchTickets: { body: { query: { field: 'category', operator: '=', value: 'request' } } },
  convertConversationToTicket: { path: { conversation_id: '101' }, body: { ticket_type_id: '1000' } },
  createTicket: { body: { ticket_type_id: '1000', contacts: [{ id: contactId(1) }] } },
  getTicket: { path: { ticket_id: '101' }, before: ['POST', '/conversations/101/convert', { ticket_type_id: '1000' }] },
  updateTicket: { path: { ticket_id: '101' }, before: ['POST', '/conversations/101/convert', { ticket_type_id: '1000' }], body: { ticket_state_id: '4', company_id: null } },
  changeTicketType: { path: { id: '1000' }, before: ['POST', `${own}/ticket-types`, { name: 'Repair' }], body: { name: 'Returns' } },
  changeTicketState: { path: { id: '1' }, body: { name: 'New' } },
  getTicketType: { path: { ticket_type_id: '1000' }, before: ['POST', '/ticket_types', { name: 'Repair' }] },
  updateTicketType: { path: { ticket_type_id: '1000' }, before: ['POST', '/ticket_types', { name: 'Repair' }], body: { name: 'Returns' } },
  createTicketTypeAttribute: { path: { ticket_type_id: '1000' }, before: ['POST', '/ticket_types', { name: 'Repair' }], body: { name: 'Size', description: '', data_type: 'integer' } },
  updateTicketTypeAttribute: { path: { ticket_type_id: '1000', attribute_id: '1001' }, before: ['POST', '/ticket_types', { name: 'Repair' }], body: { required_to_create: true } },
  signIn: { body: { email: ada.email, password: 'correct horse' } },
  startWidgetChat: { body: { sentId: 'first-message-01', text: 'Hello' } },
  replyWidgetChat: { path: { id: '101' }, body: { sentId: 'reply-message-02', text: 'Thanks' } },
  deleteWidgetSecret: { path: { id: '1000' }, before: ['POST', `${own}/widget/secrets`, undefined] },
  listTokens: { before: ['POST', `${own}/tokens`, { name: 'Script' }] },
  deleteToken: { path: { id: '1000' }, before: ['POST', `${own}/tokens`, { name: 'Script' }] },
  setAwayAdmin: { path: { admin_id: '2' }, body: { away_mode_enabled: false, away_mode_reassign: false } },
  retrieveTeam: { path: { team_id: '11' } },
  addTeam: { body: { name: 'Sales', distribution: 'manual', members: ['1'] } },
  changeTeam: { path: { id: '11' }, body: { name: 'Sales', distribution: 'round_robin', members: [] } },
  deleteTeam: { path: { id: '11' } },
  saveResponseTimes: { path: { team: '11' }, body: { zone: 'UTC', hours: [], holidays: [], firstReply: 60, nextReply: null, closing: null } },
  deleteResponseTimes: { path: { team: '12' } },
  tryResponseTimes: { body: { zone: 'UTC', hours: [], holidays: [], firstReply: 60, nextReply: null, closing: null, at: '2026-03-06T16:00' } },
  addPerson: { body: { name: 'Kim Park', email: 'kim@example.com', administrator: false, role: '1' } },
  changePerson: { path: { id: '2' }, body: { name: 'Mei', administrator: false, role: '1', active: true } },
  addRole: { body: { name: 'Helper', conversations: 'own', permissions: [] } },
  changeRole: { path: { id: '2' }, body: { name: 'Mechanic', conversations: 'all', permissions: [] } },
  deleteRole: { path: { id: '1000' }, before: ['POST', `${own}/roles`, { name: 'Helper', conversations: 'own', permissions: [] }] },
  retrieveAdmin: { path: { admin_id: '2' } },
  ShowContact: { path: { contact_id: contactId(1) } },
  ShowContactByExternalId: { path: { external_id: 'customer-1' } },
  CreateContact: { body: { email: 'ines@example.com', avatar: 'https://example.com/ines.png' } },
  UpdateContact: { path: { contact_id: contactId(1) }, body: { avatar: 'https://example.com/rosa.png' } },
  DeleteContact: { path: { contact_id: contactId(1) } },
  ArchiveContact: { path: { contact_id: contactId(1) } },
  UnarchiveContact: { path: { contact_id: contactId(1) } },
  BlockContact: { path: { contact_id: contactId(1) } },
  blockAppContact: { path: { id: contactId(5) }, body: {} },
  liftWidgetNetwork: { path: { id: '1000' }, before: ['POST', own + '/contacts/' + contactId(5) + '/block', { network: 'mark-' + contactId(5) }] },
  unblockContact: { path: { id: contactId(1) } },
  previewContactDeletion: { path: { id: contactId(1) } },
  exportContact: { path: { id: contactId(1) } },
  previewRetention: {},
  changeWidgetSettings: {
    body: {
      enabled: true,
      accent_color: '#1a56db',
      background_color: '#ffffff',
      position: 'right',
      horizontal_padding: 20,
      vertical_padding: 20,
      title: 'Support',
      greeting: 'Hi! How can we help?',
      default_language: 'en',
      languages: ['en', 'he'],
      allowed_origins: ['https://example.com'],
      intercom_compat: true,
    },
  },
  getContactDetails: { path: { id: contactId(1) } },
  MergeContact: { body: { from: contactId(5), into: contactId(1) } },
  listNotes: { path: { contact_id: contactId(1) } },
  createNote: { path: { contact_id: contactId(1) }, body: { body: 'Hello' } },
  retrieveNote: { path: { note_id: '1' } },
  listCompaniesForAContact: { path: { contact_id: contactId(1) } },
  attachContactToACompany: { path: { contact_id: contactId(1) }, body: { id: '502' } },
  detachContactFromACompany: { path: { contact_id: contactId(1), company_id: '501' } },
  RetrieveACompanyById: { path: { company_id: '501' } },
  UpdateCompany: { path: { company_id: '501' }, body: { plan: 'Gold' } },
  deleteCompany: { path: { company_id: '501' } },
  ListAttachedContacts: { path: { company_id: '501' } },
  addCompany: { body: { name: 'Lake Cargo' } },
  getInboxItem: { path: { id: '101' } },
  addInboxView: { body: { name: 'Later', state: 'snoozed', assignee: 'me', team: 'any', sort: 'newest' } },
  changeInboxView: { path: { id: '21' }, body: { name: 'Later', state: 'snoozed', assignee: 'me', team: 'any', sort: 'newest' } },
  deleteInboxView: { path: { id: '21' } },
  listColleagues: { path: { id: '101' } },
  addInboxReply: { path: { id: '101' }, body: { text: 'Hello', goes: null } },
  addInboxNote: { path: { id: '101' }, body: { text: '@Mei Tanaka look', mentions: ['2'] } },
  seeConversation: { path: { id: '101' } },
  markNotification: { path: { id: '42' }, body: { read: true } },
  readNotifications: { body: { upTo: '42' } },
  changeNotificationSettings: { body: { emails: false } },
  addSavedReply: { body: { name: 'Thanks', text: 'Thank you!', shared: false } },
  changeSavedReply: { path: { id: '31' }, body: { name: 'Hours', text: 'From 9 to 5', shared: true } },
  deleteSavedReply: { path: { id: '31' } },
  fillSavedReply: { path: { id: '101', reply: '31' } },
  retrieveConversation: { path: { conversation_id: '101' } },
  updateConversation: { path: { conversation_id: '101' }, body: { read: true } },
  deleteConversation: { path: { conversation_id: '101' } },
  manageConversation: { path: { conversation_id: '101' }, body: { message_type: 'close', type: 'admin', admin_id: '1' } },
  replyConversation: { path: { conversation_id: '101' }, body: { message_type: 'comment', type: 'admin', admin_id: '1', body: '<p>Hello</p>' } },
  retrieveHelpCenter: { path: { help_center_id: '1' } },
  createCollection: { body: { name: 'Care' } },
  retrieveCollection: { path: { collection_id: '61' } },
  updateCollection: { path: { collection_id: '61' }, body: { name: 'Care updated' } },
  deleteCollection: { path: { collection_id: '61' } },
  createArticle: { body: { title: 'Tire pressure', author_id: 1, state: 'published', body: '<p>Check weekly.</p>' } },
  retrieveArticle: { path: { article_id: '71' } },
  updateArticle: { path: { article_id: '71' }, body: { title: 'Brake check updated' } },
  deleteArticle: { path: { article_id: '71' } },
  updateHelpCenter: { body: { displayName: 'Bike Help', websiteTurnedOn: true } },
  addHelpCollection: { body: { name: 'Maintenance' } },
  changeHelpCollection: { path: { id: '61' }, body: { name: 'Basics' } },
  deleteHelpCollection: { path: { id: '61' } },
  orderHelpCollections: { body: { ids: ['61'] } },
  addHelpArticle: { body: { title: 'Chain oil', state: 'draft', bodyHtml: '<p>Oil the chain.</p>' } },
  getHelpArticle: { path: { id: '71' } },
  changeHelpArticle: { path: { id: '71' }, body: { title: 'Brake check 2', state: 'published', bodyHtml: '<p>Check.</p>' } },
  deleteHelpArticle: { path: { id: '71' } },
  orderHelpArticles: { body: { ids: ['71', '72'] } },
  createMailbox: { body: { name: 'Billing', address: 'billing@example.com', reply_domain: 'mail.example.com', enabled: true, is_default: false, handoff_delay_seconds: 120 } },
  updateMailbox: { path: { id: '61' }, body: { name: 'Support Desk', address: 'support@example.com', reply_domain: 'mail.example.com', enabled: true, is_default: true, handoff_delay_seconds: 90 } },
  deleteMailbox: { path: { id: '61' } },
  checkMailbox: { path: { id: '61' } },
  rotateMailboxToken: { path: { id: '61' } },
  ingestMailboxEmail: { path: { id: '61' }, body: { raw: 'From: rosa@example.com\r\nTo: support@example.com\r\nSubject: Hi\r\n\r\nHello\r\n' } },
}
const redirects = new Set<OperationId>(['startSingleSignOn', 'finishSingleSignOn', 'signedOut'])

describe('every operation answers as the contract says', () => {
  it.each(operationList.filter((o) => !redirects.has(o.id)))('$id', async (operation) => {
    const { id, method, path, parameters, status } = operation
    const example = examples[id]
    if (['convertConversationToTicket', 'createTicket', 'getTicket', 'updateTicket', 'makeDeskTicket', 'addDeskTicket'].includes(id)) await call('POST', '/ticket_types', { name: 'Repair' })
    if (['getDeskTicket', 'changeDeskTicket', 'replyTicket', 'deleteTicket', 'attachTagToTicket', 'detachTagFromTicket', 'searchTickets'].includes(id)) {
      await call('POST', '/ticket_types', { name: 'Repair' })
      await call('POST', '/conversations/101/convert', { ticket_type_id: '1000' })
      if (id === 'detachTagFromTicket') await call('POST', '/tickets/101/tags', { id: '1', admin_id: '1' })
    }
    if (id === 'linkTicket' || id === 'unlinkTicket') {
      await call('POST', '/ticket_types', { name: 'Check', category: 'Tracker' })
      await call('POST', '/tickets', { ticket_type_id: '1000', contacts: [{ id: contactId(1) }] })
    }
    if (example?.before) await call(...example.before)
    const value = (p: (typeof parameters)[number]) => String(sample(p.schema as Schema))
    const address = path.replace(/\{(\w+)\}/g, (_, name) => example?.path?.[name] ?? value(parameters.find((p) => p.name === name)!))
    const query = new URLSearchParams(parameters.filter((p) => p.in === 'query' && p.required).map((p) => [p.name, value(p)]))
    const wanted = described(operation).requestBody?.content?.['application/json']?.schema
    const reply = await call(method, `${address}?${query}`, example?.body ?? (wanted && sample(wanted)))
    expect([reply.status, reply.body]).toEqual([status, expect.anything()])
    if (reply.type !== 'application/json') return
    if (!described(operation).responses[status]?.content?.['application/json']?.schema) return
    const validate = ajv.compile({ $ref: pointer('paths', path, method.toLowerCase(), 'responses', String(status), 'content', 'application/json', 'schema') })
    validate(reply.body)
    expect(validate.errors ?? []).toEqual([])
  })
})

it('lists page by page', async () => {
  const first = (await call('GET', '/conversations?per_page=2')).body
  expect(first).toMatchObject({ type: 'conversation.list', total_count: 3, pages: { page: 1, total_pages: 2 } })
  const second = (await call('GET', `/conversations?per_page=2&starting_after=${first.pages.next.starting_after}`)).body
  expect(second.conversations).toHaveLength(1)
  expect(second.pages).toMatchObject({ page: 2 })
  expect(second.pages.next).toBeUndefined()
})

it('leaves private notes out of the list', async () => {
  expect(JSON.stringify((await call('GET', '/conversations/101')).body)).toContain('free exchange')
  expect(JSON.stringify((await call('GET', '/conversations')).body)).not.toContain('free exchange')
})

it('keeps what was written', async () => {
  const { body } = await call('POST', '/contacts', { role: 'lead', email: 'ines@example.com' })
  await call('PUT', `/contacts/${body.id}`, { name: 'Ines Costa' })
  expect((await call('GET', `/contacts/${body.id}`)).body).toMatchObject({ role: 'lead', email: 'ines@example.com', name: 'Ines Costa' })
  await call('DELETE', `/contacts/${body.id}`)
  expect((await call('GET', `/contacts/${body.id}`)).status).toBe(404)

  const reply = { message_type: 'comment', type: 'user', intercom_user_id: contactId(4), body: 'Or on Saturday?' }
  expect((await call('POST', '/conversations/102/reply', reply)).status).toBe(200)
  const { conversation_parts: parts } = (await call('GET', '/conversations/102')).body.conversation_parts
  expect(parts).toMatchObject([{ body: 'Or on Saturday?', author: { type: 'lead', email: 'visitor@example.com' } }])
})

it('closes, assigns and opens again', async () => {
  const parts = '/conversations/102/parts'
  expect((await call('POST', parts, { message_type: 'close', type: 'admin', admin_id: '1' })).body).toMatchObject({ state: 'closed', open: false, waiting_since: null })
  const { body } = await call('POST', parts, { message_type: 'assignment', type: 'admin', admin_id: '1', assignee_id: '2' })
  expect(body).toMatchObject({ state: 'open', admin_assignee_id: 2 })
  expect(body.conversation_parts.conversation_parts.at(-1)).toMatchObject({ part_type: 'assign_and_reopen', assigned_to: { type: 'admin', id: '2' } })
})

it('merges a lead into a user, and finds nobody twice', async () => {
  const [lead, rosa] = [contactId(5), contactId(1)]
  await call('POST', `/contacts/${lead}/notes`, { body: 'Rides to work' })
  expect((await call('POST', '/contacts/merge', { from: rosa, into: lead })).status).toBe(400)
  expect((await call('POST', '/contacts/merge', { from: lead, into: rosa })).body).toMatchObject({ name: 'Rosa Almeida', phone: '+1 555 0100' })
  expect((await call('GET', `/contacts/${rosa}/notes`)).body.total_count).toBe(2)
  expect((await call('GET', `/contacts/${lead}`)).status).toBe(404)
  expect((await call('POST', '/contacts', { external_id: 'customer-1' })).body.errors[0].code).toBe('conflict')
  await call('POST', `/contacts/${rosa}/archive`)
  expect((await call('GET', `${own}/contacts?q=rosa`)).body.contacts).toEqual([])
  expect((await call('GET', `${own}/contacts?q=rosa&view=archived`)).body.contacts).toHaveLength(1)
})

it('refuses what the contract does not allow, in the form of the API that was asked', async () => {
  for (const [method, path, body, status] of [
    ['GET', '/contacts/none', undefined, 404],
    ['GET', '/nothing', undefined, 404],
    ['PATCH', '/contacts', undefined, 405],
    ['POST', '/contacts', { name: 'Ines' }, 400],
    ['POST', '/conversations/101/reply', { type: 'admin' }, 400],
    ['GET', '/conversations?per_page=many', undefined, 400],
    ['POST', `${own}/session`, { email: 'ada@example.com' }, 400],
    ['GET', `${own}/nothing`, undefined, 404],
  ] as const) {
    const reply = await call(method, path, body)
    expect([method, path, reply.status]).toEqual([method, path, status])
    if (path.startsWith(own)) expect(reply.body.error.message).toBeTruthy()
    else {
      expect(reply.body.type).toBe('error.list')
      expect(reply.body.errors[0]).toMatchObject({ code: status === 400 ? 'parameter_invalid' : status === 404 ? 'not_found' : 'bad_request', message: expect.any(String) })
    }
  }
})

it('needs someone who is signed in', async () => {
  await call('DELETE', `${own}/session`)
  const reply = await call('GET', '/contacts')
  expect([reply.status, reply.body.errors[0].code]).toEqual([401, 'unauthorized'])
  expect((await call('GET', `${own}/session`)).body).toEqual({ user: null })
})

it('lists widget signing secrets without their values and allows two at a time', async () => {
  const path = `${own}/widget/secrets`
  const first = await call('POST', path)
  expect(first.body.secret).toBeTruthy()
  expect((await call('POST', path)).status).toBe(201)
  expect((await call('POST', path)).status).toBe(409)
  const { secrets } = (await call('GET', path)).body
  expect(secrets).toHaveLength(2)
  for (const row of secrets) expect(row).not.toHaveProperty('secret')
  expect((await call('DELETE', `${path}/${first.body.id}`)).status).toBe(204)
  expect((await call('POST', path)).status).toBe(201)
})

it('refuses a stale inbox destination without adding a reply', async () => {
  const path = own + '/inbox/101'
  const before = (await call('GET', path)).body
  const refused = await call('POST', path + '/replies', { text: 'Draft', goes: 'email' })
  expect(refused.status).toBe(409)
  expect(refused.body.error.code).toBe('goes_elsewhere')
  expect((await call('GET', path)).body.last).toEqual(before.last)
  expect((await call('POST', path + '/replies', { text: 'Sent', goes: null })).status).toBe(201)
  expect((await call('GET', path)).body.last.text).toBe('Sent')
})

it('blocks a visitor and lifts the network separately', async () => {
  const path = own + '/contacts/' + contactId(5)
  const networks = own + '/widget/networks'
  const { network } = (await call('GET', path)).body
  expect(network).toBeTypeOf('string')
  expect((await call('POST', path + '/block', { network: 'old' })).status).toBe(409)
  expect((await call('GET', path)).body.blocked).toBe(false)
  expect((await call('POST', path + '/block', { network })).status).toBe(204)
  const [group] = (await call('GET', networks)).body.networks
  expect(group.blocks[0].contact.id).toBe(contactId(5))
  expect((await call('DELETE', networks + '/' + group.id)).status).toBe(204)
  expect((await call('GET', networks)).body.networks).toEqual([])
  expect((await call('GET', path)).body.blocked).toBe(true)
})

it('shares ticket settings between both APIs', async () => {
  const type = await call('POST', '/ticket_types', { name: 'Repair' })
  const saved = await call('PUT', `${own}/ticket-types/${type.body.id}`, { name: 'Returns' })
  expect(saved.body.fields.map((f: { name: string }) => f.name)).toEqual(['_default_title_', '_default_description_'])
  expect((await call('GET', '/ticket_types')).body.data[0].name).toBe('Returns')
})

it('keeps archived ticket items with the same text as an active item', async () => {
  const items = [{ text: 'Large', archived: true }, { text: 'Large' }]
  const saved = await call('POST', `${own}/ticket-types`, { name: 'Repair', fields: [{ name: 'Size', kind: 'list', items }] })
  expect(saved.body.fields[2].items.map((item: { archived: boolean }) => item.archived)).toEqual([true, false])
})

it('keeps ticket state and fields after conversion', async () => {
  await call('POST', '/ticket_types', { name: 'Repair' })
  await call('POST', '/conversations/101/convert', { ticket_type_id: '1000', attributes: { _default_title_: 'Private' } })
  expect((await call('POST', '/tickets', { ticket_type_id: '1000', contacts: [] })).status).toBe(400)
  expect((await call('PUT', '/tickets/101', { ticket_state_id: '4', open: true })).status).toBe(400)
  await call('PUT', '/tickets/101', { ticket_state_id: '4' })
  expect((await call('GET', '/tickets/101')).body).toMatchObject({
    id: '101', ticket_attributes: { _default_title_: 'Private' }, ticket_state: { category: 'resolved' }, open: false,
  })
  expect((await call('PUT', '/tickets/101', { open: true })).body.ticket_state.category).toBe('in_progress')
})

it('shows internal work only in the inbox and tickets', async () => {
  const type = await call('POST', '/ticket_types', { name: 'Investigation', category: 'Back-office' })
  const added = await call('POST', own + '/tickets', { type: type.body.id, fields: { _default_title_: 'Private' }, contact: contactId(1), link: '101' })
  const id = added.body.id
  expect((await call('GET', own + '/inbox?ticket=internal')).body.conversations[0].ticket.title).toBe('Private')
  expect((await call('GET', '/conversations')).body.conversations.map((c: { id: string }) => c.id)).not.toContain(id)
  expect((await call('GET', '/tickets/' + id)).body.linked_objects.total_count).toBe(1)
  expect((await call('DELETE', own + '/inbox/101/links/' + id)).status).toBe(204)
  expect((await call('GET', own + '/inbox/' + id + '/ticket')).body.links).toEqual([])
})

it('keeps ticket changes and private replies in the mock', async () => {
  const type = await call('POST', '/ticket_types', { name: 'Check', category: 'Tracker' })
  const added = await call('POST', '/tickets', { ticket_type_id: type.body.id, contacts: [{ id: contactId(1) }] })
  const id = added.body.id
  const path = own + '/inbox/' + id + '/ticket'
  const edit = await call('PUT', path, { fields: { _default_title_: 'Check brakes' }, company: '501', state: '2' })
  expect(edit.body.company).toBe('501')
  expect(edit.body.changes.at(-1).state).toEqual({ from: '1', to: '2' })
  expect((await call('GET', own + '/conversation-search?q=brakes')).body.conversations[0].id).toBe(id)
  expect((await call('POST', '/conversations/' + id + '/reply', { type: 'admin', admin_id: '1', message_type: 'comment', body: 'Hello' })).status).toBe(400)
})

it('previews and keeps a tracker without the deleted contact', async () => {
  const type = await call('POST', '/ticket_types', { name: 'Incident', category: 'Tracker' })
  const added = await call('POST', '/tickets', { ticket_type_id: type.body.id, contacts: [{ id: contactId(1) }] })
  expect((await call('GET', own + '/contacts/' + contactId(1) + '/deletion')).body.keptTickets).toBe(1)
  await call('DELETE', '/contacts/' + contactId(1))
  expect((await call('GET', '/tickets/' + added.body.id)).body.contacts.contacts).toEqual([])
})

it('reports every missing required ticket field by id', async () => {
  const type = (await call('POST', own + '/ticket-types', { name: 'Repair', fields: [{ name: 'Size', kind: 'string', required: true }] })).body
  const path = own + '/inbox/101/ticket'
  const check = (reply: Awaited<ReturnType<typeof call>>) => {
    expect(reply.status).toBe(400)
    expect(Object.keys(reply.body.error.fields).sort()).toEqual([type.fields[0].id, type.fields[2].id].sort())
  }
  check(await call('POST', own + '/tickets', { type: type.id, contact: contactId(1), fields: {} }))
  check(await call('POST', path, { type: type.id, fields: {} }))
  expect((await call('POST', path, { type: type.id, fields: { _default_title_: 'Repair', Size: 'Small' } })).status).toBe(200)
  check(await call('PUT', path, { fields: { _default_title_: null, Size: '' } }))
  expect((await call('GET', path)).body.fields.Size).toBe('Small')
})

it('checks the reply destination before changing the ticket state', async () => {
  await call('POST', '/ticket_types', { name: 'Repair' })
  await call('POST', '/conversations/101/convert', { ticket_type_id: '1000' })
  const path = `${own}/inbox/101`
  const reply = (goes: string | null, ticketState: string, text = 'Fixed') =>
    call('POST', path + '/replies', { text, goes, ticketState })
  expect((await reply('email', '4')).status).toBe(409)
  expect((await reply(null, '99')).status).toBe(400)
  expect((await reply(null, '4', '')).status).toBe(400)
  expect((await call('GET', path)).body.ticket.state).toBe('1')
  expect((await reply(null, '4')).status).toBe(201)
  expect((await call('GET', path)).body).toMatchObject({ ticket: { state: '4' }, state: 'closed', last: { text: 'Fixed' } })
})
