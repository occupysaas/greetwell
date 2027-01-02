import { afterEach, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, ref } from 'vue'
import { createPinia } from 'pinia'
import { ada, inboxItem, newPart, fromAdmin, seed } from '../../mock/data'
import { i18n } from '../i18n'
import { useSessionStore } from '../stores/session'
import { start, end } from '../live/connection'
import ConversationView from '../inbox/ConversationView.vue'
import { readFilter, sameFilter, standard, writeFilter } from '../inbox/filter'
import { readSearch, writeSearch } from '../inbox/search'

it('keeps ticket filters in views and searches', () => {
  const query = { ticket: 'internal', ticketType: '8', ticketState: '1' }
  const view = readFilter(query)
  expect(writeFilter(view)).toEqual(query)
  expect(sameFilter(standard, view)).toBe(false)
  expect(writeSearch(readSearch({ ...query, q: 'needle' })!)).toEqual({ ...query, q: 'needle' })
  expect(readFilter({ ticket: 'bad', ticketType: '-1' })).toEqual(standard)
})

const root = document.createElement('div')
let app: ReturnType<typeof createApp>
afterEach(() => {
  app?.unmount()
  root.remove()
  end()
  vi.unstubAllGlobals()
})
const button = (label: string) => [...root.querySelectorAll('button')].find(b => b.textContent.trim() === label)
async function enter(input: HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement, value: string) {
  input.value = value
  input.dispatchEvent(new Event(input.tagName === 'SELECT' ? 'change' : 'input'))
  await nextTick()
}
const submit = (selector = 'dialog[open] form') => root.querySelector(selector)!.dispatchEvent(new Event('submit'))
async function open(category: 'Customer' | 'Tracker' | null, write = true, types = true) {
  const state = seed()
  const chat = state.conversations[0]!
  const item = inboxItem(chat, state.contacts, state.teams, [], [])
  const fields = ['_default_title_', '_default_description_'].map((name, i) => ({ name, id: String(i+5), builtIn: true, kind: 'string', required: true, items: [] }))
  const type = { id: '8', name: 'Repair', category: category ?? 'Customer', fields, states: ['1','2'] }
  const states = ['Submitted','Finished'].map((name,i) => ({ name, id: String(i+1) }))
  const part = newPart(1099, 'ticket_field', '', fromAdmin('1'), 100)
  chat.conversation_parts.conversation_parts.push(part)
  const ticket = { number: '42', type: '8', state: '1', fields: { _default_title_: 'Wheel' }, links: [], company: null,
    changes: [{ part: part.id, field: { name: '_default_title_', from: 'Tyre', to: 'Wheel' } }] }
  if (category) item.ticket = { ...ticket, category, title: 'Wheel' }
  let refresh!: () => void
  vi.stubGlobal('EventSource', class {
    onmessage?: (event: { data: string }) => void
    constructor() { refresh = () => this.onmessage?.({ data: JSON.stringify({ kind: 'conversation', id: '101' }) }) }
    close() {}
  })
  start(async () => {})
  const sent: unknown[] = []
  vi.stubGlobal('fetch', async (request: Request) => {
    const path = new URL(request.url).pathname
    if (path.endsWith('/ticket-types')) return Response.json({ types: types ? [type] : [], states })
    if (path.endsWith('/inbox/101')) return Response.json(item)
    if (path.endsWith('/conversations/101')) return Response.json(chat)
    if (path.endsWith('/ticket') && request.method === 'GET') return Response.json(ticket)
    if (request.method === 'POST' || request.method === 'PUT' && path.endsWith('/ticket')) {
      sent.push({ path, body: await request.json() })
      if (sent.length === 1) return Response.json({ error: { fields: { 5: 'missing', 6: 'missing' } } }, { status: 400 })
    }
    return Response.json({ people: [], colleagues: [] })
  })
  const pinia = createPinia()
  app = createApp(ConversationView, { id: '101', me: '1', teammates: [], teams: [] }).use(pinia)
  useSessionStore(pinia).user = { ...ada, administrator: false, access: { conversations: 'all', permissions: write ? ['write_conversations'] : [] } }
  document.body.append(root)
  app.component('RouterLink', {}).use(i18n).mount(root)
  await vi.waitFor(() => expect(root.querySelector('ol')).toBeTruthy())
  return { sent, ticket, refresh, type, states }
}

it('lets a non-admin convert, with private fields and errors by id', async () => {
  const { sent } = await open(null)
  button('Make a ticket')!.click()
  await nextTick()
  await nextTick()
  await enter(root.querySelector('dialog[open] select')!, '8')
  expect(root.textContent).toContain('Customers don’t see these fields.')
  expect(root.textContent).toContain('Description')
  submit()
  await vi.waitFor(() => expect(root.querySelectorAll('dialog[open] input[aria-invalid=true]')).toHaveLength(2))
  expect(root.textContent?.match(/Fill this in\./g)).toHaveLength(2)
  expect(sent[0]).toMatchObject({ path: '/api/greetwell/1/inbox/101/ticket', body: { type: '8' } })
})
it('shows no ticket controls before setup', async () => {
  await open(null, true, false)
  expect(root.textContent).not.toMatch(/ticket/i)
})
it('shows history but no actions to readers', async () => {
  await open('Tracker', false)
  expect(root.textContent).toMatch(/Internal.*Repair.*42/s)
  expect(root.textContent).toMatch(/Title.*Tyre.*Wheel/s)
  expect(root.textContent).not.toContain('_default_')
  expect(button('Edit') || button('Link') || root.querySelector('textarea')).toBeFalsy()
})
it('keeps an internal note private even after sending', async () => {
  const { sent } = await open('Tracker')
  expect(button('Reply')).toBeUndefined()
  const area = root.querySelector('textarea')!
  await enter(area, 'Private')
  for (const n of [1,2]) {
    area.closest('form')!.dispatchEvent(new Event('submit'))
    await vi.waitFor(() => expect(sent).toHaveLength(n))
  }
  expect(sent[1]).toMatchObject({ path: '/api/greetwell/1/inbox/101/notes' })
  expect(button('Send')).toBeUndefined()
})
it('sends state with text, retaining both through failure and live changes', async () => {
  const { sent, refresh, ticket } = await open('Customer')
  const area = root.querySelector('textarea')!
  const form = area.closest('form')!
  const select = form.querySelector('select')!
  expect(select.value).toBe('')
  await enter(area, 'Ready')
  await enter(select, '2')
  ticket.fields._default_title_ = 'New wheel'
  refresh()
  await vi.waitFor(() => expect(root.textContent).toContain('New wheel'))
  form.dispatchEvent(new Event('submit'))
  await vi.waitFor(() => expect(sent[0]).toMatchObject({ body: { text: 'Ready', ticketState: '2' } }))
  expect(area.value).toBe('Ready')
  expect(select.value).toBe('2')
  form.dispatchEvent(new Event('submit'))
  await vi.waitFor(() => expect(select.value).toBe(''))
  expect(area.value).toBe('')
})
it('reads the states again after a refused answer and keeps the text', async () => {
  const { type, states } = await open('Customer')
  const area = root.querySelector('textarea')!
  const form = area.closest('form')!
  const select = form.querySelector('select')!
  await enter(area, 'Ready')
  await enter(select, '2')
  type.states = ['1']
  states[0]!.name = 'Received'
  form.dispatchEvent(new Event('submit'))
  await vi.waitFor(() => expect(select.textContent).toContain('Received'))
  expect(select.textContent).not.toContain('Finished')
  expect(select.value).toBe('')
  expect(area.value).toBe('Ready')
})
it('keeps what was typed in a field that is archived meanwhile', async () => {
  const { type, sent } = await open('Customer')
  button('Edit')!.click()
  await nextTick()
  await nextTick()
  const field = [...root.querySelectorAll<HTMLInputElement>('dialog[open] input')].at(0)!
  await enter(field, 'Long story')
  Object.assign(type.fields[0]!, { archived: true })
  submit()
  const dialog = () => root.querySelector('dialog[open]')
  await vi.waitFor(() => expect(sent).toHaveLength(1))
  await new Promise(resolve => setTimeout(resolve))
  submit()
  await vi.waitFor(() => expect(dialog()?.textContent).toContain('has been archived'))
  expect([...dialog()!.querySelectorAll('input')].map(i => i.value)).toContain('Long story')
  expect(sent).toHaveLength(1)
})
it('keeps a draft and explains competing edits', async () => {
  const { sent, refresh, ticket } = await open('Customer')
  button('Edit')!.click()
  await nextTick()
  await nextTick()
  const title = root.querySelector<HTMLInputElement>('dialog[open] input')!
  await enter(title, 'Mine')
  ticket.fields._default_title_ = 'Theirs'
  refresh()
  await vi.waitFor(() => expect(root.textContent).toContain('Theirs'))
  submit()
  await nextTick()
  expect(root.textContent).toContain('changed')
  expect(title.value).toBe('Mine')
  expect(sent).toEqual([])
  expect(root.querySelector('dialog[open]')?.textContent).toContain('Now: Theirs')
  ticket.fields._default_title_ = 'Later'
  vi.useFakeTimers()
  try {
    refresh()
    await vi.advanceTimersByTimeAsync(3000)
  } finally {
    vi.useRealTimers()
  }
  await vi.waitFor(() => expect(root.textContent).toContain('Later'))
  submit()
  await nextTick()
  expect(root.querySelector('dialog[open]')?.textContent).toContain('Now: Later')
  expect(sent).toEqual([])
  submit()
  await vi.waitFor(() => expect(sent[0]).toMatchObject({ body: { fields: { _default_title_: 'Mine' } } }))
})

it.each([true,false])('offers email only with a mailbox (%s) and links internal work without a channel', async hasMailbox => {
  const { default: TicketForm } = await import('./TicketForm.vue')
  const types = ['Customer','Tracker'].map((category,i) => ({ id: String(i+1), category, name: category, fields: [] }))
  const bodies: unknown[] = []
  vi.stubGlobal('fetch', async (request: Request) => {
    bodies.push(await request.json())
    return Response.json({ id: '90' })
  })
  document.body.append(root)
  app = createApp(TicketForm, { open: true, settings: { types, states: [], hasMailbox }, contact: '3' }).use(i18n)
  app.mount(root)
  await nextTick()
  await enter(root.querySelector('select')!, '1')
  expect(!!root.querySelector('option[value=email]')).toBe(hasMailbox)
  if (hasMailbox) await enter(root.querySelectorAll('select')[1]!, 'email')
  submit()
  await vi.waitFor(() => expect(bodies[0]).toMatchObject({ contact: '3', channel: hasMailbox ? 'email' : 'messenger' }))
  app.unmount()
  app = createApp(TicketForm, { open: true, settings: { types, states: [], hasMailbox }, contact: '3', link: '101' }).use(i18n)
  app.mount(root)
  await nextTick()
  await enter(root.querySelector('select')!, '2')
  expect(root.querySelector('option[value=email]')).toBeNull()
  submit()
  await vi.waitFor(() => expect(bodies[1]).toEqual({ type: '2', fields: {}, contact: '3', link: '101' }))
})

it('sends field names, list ids, false, local time and numbers, and keeps them on conflict', async () => {
  const { default: TicketForm } = await import('./TicketForm.vue')
  const fields = ['string', 'integer', 'decimal', 'boolean', 'list', 'datetime'].map(kind => ({
    id: kind, name: 'My ' + kind, kind, items: [{ id: '33', text: 'Small' }], multiline: kind === 'string',
  }))
  const settings = { types: [{ id: '1', fields }], states: [] }
  const ticket = { type: '1', fields: {}, company: null }
  const bodies: unknown[] = []
  vi.stubGlobal('fetch', async (request: Request) => {
    bodies.push(await request.json())
    return Response.json({ error: {} }, { status: 409 })
  })
  document.body.append(root)
  app = createApp(TicketForm, { id: '101', open: true, settings, ticket }).use(i18n)
  app.mount(root)
  await nextTick()
  const inputs = root.querySelectorAll<HTMLInputElement>('textarea, input, select')
  const time = '2026-05-02T12:34'
  for (const [i, text] of ['One\nTwo', '0', '2.5', 'false', '33', time].entries()) await enter(inputs[i]!, text)
  submit()
  await vi.waitFor(() => expect(root.textContent).toContain('Someone else changed'))
  expect(bodies).toEqual([{ fields: { 'My string': 'One\nTwo', 'My integer': 0, 'My decimal': 2.5, 'My boolean': false, 'My list': '33', 'My datetime': new Date(time).getTime() / 1000 } }])
  expect(inputs[0]!.value).toBe('One\nTwo')
})

it('keeps a draft when a different field changes and sends only the edit', async () => {
  const { sent, refresh, ticket } = await open('Customer')
  button('Edit')!.click()
  await nextTick()
  await nextTick()
  const description = root.querySelectorAll<HTMLInputElement>('dialog[open] input')[1]!
  await enter(description, 'Check the rim')
  ticket.fields._default_title_ = 'Another wheel'
  refresh()
  await vi.waitFor(() => expect(root.textContent).toContain('Another wheel'))
  submit()
  await vi.waitFor(() => expect(sent[0]).toEqual({
    path: '/api/greetwell/1/inbox/101/ticket', body: { fields: { _default_description_: 'Check the rim' } },
  }))
})

it('checks the current company again before replacing it', async () => {
  const { default: TicketForm } = await import('./TicketForm.vue')
  const settings = { types: [{ id: '1', fields: [], states: [], category: 'Customer' as const, name: 'Repair', description: '', icon: '', archived: false }], states: [] }
  const company = ref('1')
  const bodies: unknown[] = []
  vi.stubGlobal('fetch', async (request: Request) => {
    bodies.push(await request.json())
    return Response.json({})
  })
  document.body.append(root)
  app = createApp(() => h(TicketForm, {
    id: '101', open: true, settings,
    ticket: { number: '1', type: '1', state: '1', fields: {}, company: company.value, links: [], changes: [] },
    companies: [{ value: company.value, label: 'Shop ' + company.value }],
  })).use(i18n)
  app.mount(root)
  await nextTick()
  root.querySelector<HTMLButtonElement>('button[aria-label="Clear: Company"]')!.click()
  for (const id of ['2', '3']) {
    company.value = id
    await nextTick()
    submit()
    await nextTick()
    expect(root.textContent).toContain('Now: Shop ' + id)
    expect(bodies).toHaveLength(0)
  }
  submit()
  await vi.waitFor(() => expect(bodies).toEqual([{ fields: {}, company: null }]))
})

it('retries failed settings when the next conversation opens', async () => {
  const { useTickets } = await import('./tickets')
  const show = ref(false)
  let reads = 0
  vi.stubGlobal('fetch', async (request: Request) => {
    if (request.url.endsWith('/ticket-types')) {
      if (++reads === 1) throw new Error()
      return Response.json({ types: [], states: [] })
    }
    return new Response(null, { status: 404 })
  })
  app = createApp({
    setup() {
      useTickets()
      return () => show.value ? h(ConversationView, { id: '101', me: '1', teammates: [], teams: [] }) : null
    },
  }).use(createPinia()).use(i18n)
  app.mount(root)
  await vi.waitFor(() => expect(reads).toBe(1))
  await new Promise(resolve => setTimeout(resolve))
  show.value = true
  await vi.waitFor(() => expect(reads).toBe(2))
})

it('checks each unknown state once across repeated refreshes', async () => {
  const { useTicketText } = await import('./tickets')
  let reads = 0
  vi.stubGlobal('fetch', async () => {
    reads++
    return Response.json({ types: [{ id: '8' }], states: [] })
  })
  let check!: ReturnType<typeof useTicketText>['check']
  app = createApp({
    setup() {
      check = useTicketText().check
      return () => null
    },
  }).use(i18n)
  app.mount(root)
  for (const state of ['4', '4', '5', '4']) await check([{ type: '8', state }])
  expect(reads).toBe(3)
})
