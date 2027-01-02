import SearchFilters from '../inbox/SearchFilters.vue'
import { createPinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick, type Component } from 'vue'
import { ada, contactId } from '../../mock/data'
import { createMockServer } from '../../mock/server'
import { api } from '../api/client'
import ContactProfile from '../contacts/ContactProfile.vue'
import { i18n } from '../i18n'
import ConversationView from '../inbox/ConversationView.vue'
import InboxList from '../inbox/InboxList.vue'
import ViewForm from '../inbox/ViewForm.vue'
import { standard } from '../inbox/filter'
import { useSessionStore } from '../stores/session'

const root = document.createElement('div')
let app: ReturnType<typeof createApp>
function mount(component: Component, props: Record<string, unknown>) {
  const pinia = createPinia()
  app = createApp(component, props).use(pinia).use(i18n)
  useSessionStore(pinia).user = ada
  document.body.append(root)
  app.component('RouterLink', { template: '<a><slot /></a>' }).mount(root)
}
afterEach(() => {
  app?.unmount()
  root.remove()
  vi.unstubAllGlobals()
})
const contact = contactId(1)
async function setup() {
  vi.stubGlobal('fetch', createMockServer())
  const { data } = await api.POST('/api/greetwell/1/ticket-types', { body: { name: 'Incident', category: 'Tracker' } })
  const type = data!.id
  const added = await api.POST('/api/greetwell/1/tickets', { body: { type, contact, fields: { _default_title_: 'Outage' }, link: '101' } })
  return { type, id: added.data!.id }
}
const button = (name: string) => [...root.querySelectorAll('button')].find(b => b.textContent.trim() === name || b.getAttribute('aria-label') === name)!
async function click(name: string) {
  button(name).click()
  await nextTick()
  await nextTick()
}
const roster = { teammates: [], teams: [] }

it('shows the ticket summary in a filtered list', async () => {
  const { type } = await setup()
  mount(InboxList, { filter: { ...standard, assignee: 'any', ticket: 'internal', ticketType: type } })
  await vi.waitFor(() => expect(root.textContent).toMatch(/Internal · Incident · #\d+ · Submitted · Outage/))
  expect(root.querySelectorAll('[data-conversation]')).toHaveLength(1)
})

it('saves the three ticket filters in a view', async () => {
  const { type } = await setup()
  const filter = { ticket: 'internal', ticketType: type, ticketState: '1' }
  mount(ViewForm, { ...roster, open: true, now: { ...standard, ...filter } })
  await vi.waitFor(() => expect(root.textContent).toContain('Incident'))
  const name = root.querySelector('input')!
  name.value = 'Problems'
  name.dispatchEvent(new Event('input'))
  root.querySelector('form')!.dispatchEvent(new Event('submit'))
  await vi.waitFor(async () => {
    const { data } = await api.GET('/api/greetwell/1/inbox-views')
    expect(data?.saved.find(v => v.name === 'Problems')).toMatchObject(filter)
  })
})

it('offers contact creation and explains private exports and retained tickets', async () => {
  await setup()
  mount(ContactProfile, { id: contact })
  await vi.waitFor(() => expect(button('New ticket')).toBeTruthy())
  await click('New ticket')
  expect(root.querySelector('dialog[open]')?.textContent).toContain('Incident')
  root.querySelector<HTMLButtonElement>('dialog[open] footer button')!.click()
  await nextTick()
  await click('More actions')
  await click('Export data')
  expect(root.querySelector('dialog[open]')?.textContent).toContain('ticket fields and internal tickets')
  root.querySelector<HTMLButtonElement>('dialog[open] footer button')!.click()
  await nextTick()
  await click('More actions')
  await click('Delete')
  await vi.waitFor(() => expect(root.querySelector('dialog[open]')?.textContent).toContain('Internal tickets kept (1)'))
})

it('changes state, edits fields and removes a visible link', async () => {
  const { id } = await setup()
  mount(ConversationView, { id, me: '1', ...roster })
  await vi.waitFor(() => expect(button('Unlink')).toBeTruthy())
  const select = root.querySelector<HTMLSelectElement>('section select')!
  select.value = '2'
  select.dispatchEvent(new Event('change'))
  await vi.waitFor(() => expect(root.textContent).toContain('changed State from Submitted to In progress'))
  await click('Edit')
  const title = root.querySelector<HTMLInputElement>('dialog[open] input')!
  title.value = 'Restored'
  title.dispatchEvent(new Event('input'))
  root.querySelector('dialog[open] form')!.dispatchEvent(new Event('submit'))
  await vi.waitFor(() => expect(root.textContent).toContain('changed Title from Outage to Restored'))
  await click('Unlink')
  await vi.waitFor(() => expect(button('Unlink')).toBeFalsy())
  await click('Link')
  const search = root.querySelector<HTMLInputElement>('dialog[open] input')!
  search.focus()
  search.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown' }))
  await vi.waitFor(() => expect(root.querySelector('[role=option]')).toBeTruthy())
  root.querySelector<HTMLElement>('[role=option]')!.click()
  root.querySelector('dialog[open] form')!.dispatchEvent(new Event('submit'))
  await vi.waitFor(() => expect(button('Unlink')).toBeTruthy())
})

it('shows the selected company and lets the team clear it', async () => {
  const { id } = await setup()
  const params = { path: { id } }
  const company = await api.GET('/companies/{company_id}', { params: { path: { company_id: '501' } } })
  await api.PUT('/api/greetwell/1/inbox/{id}/ticket', { params, body: { company: '501' } })
  mount(ConversationView, { id, me: '1', ...roster })
  await vi.waitFor(() => expect(root.querySelector('section dl')?.textContent).toContain(company.data!.name))
  await click('Edit')
  root.querySelector<HTMLButtonElement>('dialog[open] button[aria-label="Clear: Company"]')!.click()
  root.querySelector('dialog[open] form')!.dispatchEvent(new Event('submit'))
  await vi.waitFor(async () => expect((await api.GET('/api/greetwell/1/inbox/{id}/ticket', { params })).data?.company).toBeNull())
})

it('keeps an old state visible but offers only the states still in use', async () => {
  const { type, id } = await setup()
  const mock = globalThis.fetch
  vi.stubGlobal('fetch', async (request: Request) => {
    const result = await mock(request)
    if (!request.url.endsWith('/ticket-types')) return result
    const data = await result.json()
    data.types.find((row: { id: string }) => row.id === type).states = ['2', '4']
    return Response.json(data)
  })
  mount(ConversationView, { id, me: '1', ...roster })
  await vi.waitFor(() => expect(root.querySelector('section select option:disabled')?.textContent).toBe('Submitted'))
  expect([...root.querySelectorAll<HTMLOptionElement>('section select option')].filter(o => !o.disabled).map(o => o.value)).toEqual(['2', '4'])
})

it('restores the opener when an open editor unmounts', async () => {
  const { id } = await setup()
  mount(ConversationView, { id, me: '1', ...roster })
  await vi.waitFor(() => expect(button('Edit')).toBeTruthy())
  button('Edit').focus()
  await click('Edit')
  const cancel = root.querySelector<HTMLButtonElement>('dialog[open] footer button')!
  cancel.focus()
  cancel.click()
  await nextTick()
  await nextTick()
  expect(document.activeElement === button('Edit')).toBe(true)
})

it('focuses the new heading when conversion removes the opener', async () => {
  await setup()
  const { data } = await api.POST('/api/greetwell/1/ticket-types', { body: { name: 'Repair' } })
  mount(ConversationView, { id: '101', me: '1', ...roster })
  await vi.waitFor(() => expect(button('Make a ticket')).toBeTruthy())
  button('Make a ticket').focus()
  await click('Make a ticket')
  const select = root.querySelector<HTMLSelectElement>('dialog[open] select')!
  select.value = data!.id
  select.dispatchEvent(new Event('change'))
  await nextTick()
  const input = root.querySelector<HTMLInputElement>('dialog[open] input')!
  input.value = 'Wheel'
  input.dispatchEvent(new Event('input'))
  root.querySelector('dialog[open] form')!.dispatchEvent(new Event('submit'))
  await vi.waitFor(() => expect(root.querySelector('section h3')?.textContent).toContain('Wheel'))
  expect(document.activeElement === root.querySelector('section h3')).toBe(true)
})

it('names and unlinks existing internal work on a plain conversation', async () => {
  await setup()
  mount(ConversationView, { id: '101', me: '1', ...roster })
  await vi.waitFor(() => expect(root.querySelector('section ul')?.textContent).toContain('Outage'))
  const list = root.querySelector('section ul')!
  expect(document.getElementById(list.getAttribute('aria-labelledby')!)?.textContent).toBe('Linked')
  expect(button('Unlink').getAttribute('aria-label')).toContain('Outage')
  await click('Unlink')
  await vi.waitFor(() => expect(button('Unlink')).toBeFalsy())
})

it.each([true, false])('collapses ticket filters unless already filtered (%s)', async active => {
  await setup()
  mount(SearchFilters, { collapsible: true, tickets: active ? { ticketState: '1' } : {} })
  await vi.waitFor(() => expect(button('Tickets')).toBeTruthy())
  expect(button('Tickets').getAttribute('aria-expanded')).toBe(String(active))
  expect(root.querySelectorAll('select')).toHaveLength(active ? 3 : 0)
  await click('Tickets')
  expect(root.querySelectorAll('select')).toHaveLength(active ? 0 : 3)
})

it('skips the empty source and describes setting and clearing values', async () => {
  const { id } = await setup()
  const params = { path: { id } }
  for (const text of ['Detail', null]) await api.PUT('/api/greetwell/1/inbox/{id}/ticket', { params, body: { fields: { _default_description_: text } } })
  mount(ConversationView, { id, me: '1', ...roster })
  await vi.waitFor(() => expect(root.querySelector('ol')).toBeTruthy())
  expect(root.querySelector('[data-part=source]')).toBeNull()
  expect(root.textContent).toContain('set State to Submitted')
  expect(root.textContent).toContain('set Description to Detail')
  expect(root.textContent).toContain('cleared Description')
})

it.each(['list', 'conversation'])('reloads late definitions once in the %s', async where => {
  const { id } = await setup()
  const mock = globalThis.fetch
  let reads = 0
  vi.stubGlobal('fetch', async (request: Request) => {
    if (!request.url.endsWith('/ticket-types')) return mock(request)
    const data = await (await mock(request)).json()
    if (++reads === 1) data.types = []
    data.states = []
    return Response.json(data)
  })
  if (where === 'list') mount(InboxList, { filter: { ...standard, assignee: 'any' } })
  else mount(ConversationView, { id, me: '1', ...roster })
  await vi.waitFor(() => expect(root.textContent).toContain('Incident'))
  expect(reads).toBe(2)
})
