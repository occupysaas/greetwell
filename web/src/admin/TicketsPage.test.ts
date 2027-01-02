import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { api, type Schemas } from '../api/client'
import { i18n, loadLanguage } from '../i18n'
import LogList from './LogList.vue'
import TicketsPage from './TicketsPage.vue'

const root = document.createElement('div')
let app: ReturnType<typeof createApp>
const states = (['submitted', 'in_progress', 'waiting_on_customer', 'resolved'] as const).map((category, i) =>
  ({ category, id: String(i + 1), name: null, customerName: null, archived: false }))
const repair: Schemas['DeskTicketType'] = {
  id: '8', name: 'Repair', description: '', icon: '🔧', category: 'Customer', archived: false,
  states: ['1', '2', '4'], fields: [
    { id: '6', builtIn: true, name: '_default_title_', required: true, archived: false, description: '', multiline: false, kind: 'string', items: [] },
    { id: '7', builtIn: false, name: 'Size', required: false, archived: false, description: '', multiline: false, kind: 'list',
      items: [{ id: 'a', text: 'Small', archived: false }, { id: 'b', text: 'Large', archived: false }] },
  ],
}
function mount(types: Schemas['DeskTicketType'][] = [], fail = false) {
  const get = vi.fn().mockResolvedValue({ data: { types, states } })
  if (fail) get.mockRejectedValueOnce(new Error())
  vi.spyOn(api, 'GET').mockImplementation(get)
  document.body.append(root)
  app = createApp(TicketsPage).use(i18n)
  app.component('RouterLink', {})
  app.mount(root)
}
afterEach(() => {
  app.unmount()
  i18n.global.locale.value = 'en'
  root.remove()
  vi.restoreAllMocks()
})
function button(name: string) {
  return [...root.querySelectorAll('button')].find(b => (b.getAttribute('aria-label') ?? b.textContent.trim()) === name)!
}
async function click(name: string) {
  button(name).click()
  await nextTick()
}
async function enter(input: HTMLInputElement | HTMLSelectElement, value: string) {
  input.value = value
  input.dispatchEvent(new Event(input.tagName === 'SELECT' ? 'change' : 'input'))
  await nextTick()
}
const inputs = () => [...root.querySelectorAll<HTMLInputElement>('dialog input[type=text]')]
const submit = async () => {
  root.querySelector('form')!.dispatchEvent(new Event('submit'))
  await nextTick()
}
const ok = { response: new Response() }

it('retries, explains tickets and asks before discarding a changed type', async () => {
  mount([], true)
  await vi.waitFor(() => expect(button('Try again')).toBeTruthy())
  await click('Try again')
  await vi.waitFor(() => expect(root.textContent).toContain('A ticket'))
  button('New type').focus()
  await click('New type')
  expect(root.textContent).toContain('Customers see this name')
  expect(root.textContent).toContain('Title')
  expect(root.innerHTML).not.toContain('_default_')
  await enter(inputs()[0]!, 'Refund')
  expect(root.textContent).toContain('Customers can follow')
  await enter(root.querySelector('select')!, 'Back-office')
  expect(root.textContent).toContain('checking a payment')
  await enter(root.querySelector('select')!, 'Tracker')
  expect(root.textContent).toContain('like an outage')
  expect(root.textContent).not.toContain('Customers see this name')
  await click('Cancel')
  await click('Keep editing')
  expect(inputs()[0]!.value).toBe('Refund')
  await click('Cancel')
  await click('Discard')
  expect(root.querySelector('dialog[open]')).toBeNull()
  expect(document.activeElement).toBe(button('New type'))
})

it('creates ordered fields, keeping keyboard focus and leaving built-ins to the server', async () => {
  const post = vi.fn().mockResolvedValue(ok)
  vi.spyOn(api, 'POST').mockImplementation(post)
  mount()
  await vi.waitFor(() => expect(button('New type')).toBeTruthy())
  await click('New type')
  await enter(inputs()[0]!, 'Repair')
  await enter(inputs()[1]!, '🔧')
  for (const name of ['Size', 'Colour']) {
    await click('Add field')
    await enter(document.activeElement as HTMLInputElement, name)
  }
  await click('Move up: Colour')
  expect(document.activeElement?.closest('fieldset')?.textContent).toContain('Colour')
  await submit()
  expect(post).toHaveBeenCalledWith('/api/greetwell/1/ticket-types', { body: expect.objectContaining({
    name: 'Repair', icon: '🔧', states: ['1', '2', '3', '4'], fields: [expect.objectContaining({ name: 'Colour' }), expect.objectContaining({ name: 'Size' })],
  }) })
})

it('shows active types first, preserves item IDs and archives without deleting', async () => {
  const put = vi.fn().mockResolvedValue(ok)
  vi.spyOn(api, 'PUT').mockImplementation(put)
  mount([{ ...repair, name: 'Old', id: '9', archived: true }, repair])
  await vi.waitFor(() => expect(button('Edit: Repair')).toBeTruthy())
  expect(root.textContent!.indexOf('Repair')).toBeLessThan(root.textContent!.indexOf('Old'))
  expect(root.textContent).toContain('Customer · Fields: 2 · States: 3')
  await click('Edit: Repair')
  expect(root.innerHTML).not.toContain('_default_')
  expect(button('Archive: Title')).toBeUndefined()
  await enter(inputs().find(i => i.value === 'Small')!, 'Tiny')
  await click('Archive: Large')
  await click('Archive: Size')
  await submit()
  expect(put.mock.calls[0]![1].body.fields).toEqual([
    expect.objectContaining({ id: '6', name: '_default_title_' }),
    expect.objectContaining({ id: '7', archived: true, items: [{ id: 'a', text: 'Tiny', archived: false }, { id: 'b', text: 'Large', archived: true }] }),
  ])
})

it('leaves an unchanged list out of the request', async () => {
  const put = vi.fn().mockResolvedValue(ok)
  vi.spyOn(api, 'PUT').mockImplementation(put)
  mount([repair])
  await vi.waitFor(() => expect(button('Edit: Repair')).toBeTruthy())
  await click('Edit: Repair')
  await enter(inputs()[0]!, 'Fix')
  await submit()
  const sent = put.mock.calls[0]![1].body
  expect(sent.name).toBe('Fix')
  expect(JSON.parse(JSON.stringify(sent)).fields[1]).not.toHaveProperty('items')
})
it('focuses invalid values and keeps the draft when a used category is refused', async () => {
  const put = vi.fn().mockResolvedValue({ response: new Response(null, { status: 400 }), error: { error: { fields: { category: 'invalid' } } } })
  vi.spyOn(api, 'PUT').mockImplementation(put)
  mount([repair])
  await vi.waitFor(() => expect(button('Edit: Repair')).toBeTruthy())
  await click('Edit: Repair')
  await enter(inputs()[0]!, 'x'.repeat(256))
  await submit()
  expect(document.activeElement).toBe(inputs()[0])
  expect(put).not.toHaveBeenCalled()
  await enter(inputs()[0]!, 'Returns')
  await enter(root.querySelector('select')!, 'Back-office')
  await submit()
  await vi.waitFor(() => expect(root.querySelector('select')!.disabled).toBe(true))
  expect(root.querySelector('select')!.value).toBe('Customer')
  expect(inputs()[0]!.value).toBe('Returns')
})

it('keeps translated defaults for the name that was not edited', async () => {
  const put = vi.fn().mockResolvedValue(ok)
  vi.spyOn(api, 'PUT').mockImplementation(put)
  mount()
  await vi.waitFor(() => expect(button('Edit: Waiting on customer')).toBeTruthy())
  await click('Edit: Waiting on customer')
  expect(inputs().map(i => i.value)).toEqual(['Waiting on customer', 'Waiting on you'])
  await enter(inputs()[1]!, 'Please reply')
  await submit()
  expect(put).toHaveBeenCalledWith('/api/greetwell/1/ticket-states/{id}', { params: { path: { id: '3' } }, body: { customerName: 'Please reply', archived: false } })
})

it('checks the required categories and sends the chosen state order', async () => {
  const post = vi.fn().mockResolvedValue(ok)
  vi.spyOn(api, 'POST').mockImplementation(post)
  mount()
  await vi.waitFor(() => expect(button('New type')).toBeTruthy())
  await click('New type')
  await enter(inputs()[0]!, 'Refund')
  const submitted = root.querySelector<HTMLInputElement>('input[type=checkbox]')!
  submitted.click()
  await nextTick()
  await submit()
  expect(post).not.toHaveBeenCalled()
  expect(document.activeElement?.textContent).toContain('Choose at least one')
  submitted.click()
  await nextTick()
  await click('Move up: Submitted')
  await submit()
  expect(post.mock.calls[0]![1].body.states).toEqual(['2', '3', '1', '4'])
})

it('counts active types separately and pages the archive', async () => {
  mount(Array.from({ length: 101 }, (_, i) => ({ ...repair, name: 'Type ' + i, id: String(i), archived: i >= 99 })))
  await vi.waitFor(() => expect(button('New type')).toBeTruthy())
  expect(button('New type').disabled).toBe(false)
  expect(button('Edit: Type 100')).toBeUndefined()
  await click('Next')
  expect(button('Edit: Type 100')).toBeTruthy()
})

it('checks unique items and the item limit next to the list', async () => {
  const list = repair.fields[1]!
  mount([{ ...repair, fields: [{ ...list, items: Array.from({ length: 100 }, (_, i) => ({ id: String(i), text: String(i), archived: false })) }] }])
  await vi.waitFor(() => expect(button('Edit: Repair')).toBeTruthy())
  await click('Edit: Repair')
  expect(button('Add item')).toBeUndefined()
  expect(root.textContent).toContain('100 active')
  await click('Archive: 99')
  await click('Add item')
  const item = document.activeElement as HTMLInputElement
  await enter(item, ' 5 ')
  await submit()
  expect(item.getAttribute('aria-invalid')).toBe('true')
})

it('creates a state with two names and reports a refused archive on the checkbox group', async () => {
  const post = vi.fn().mockResolvedValue(ok)
  vi.spyOn(api, 'POST').mockImplementation(post)
  vi.spyOn(api, 'PUT').mockImplementation(vi.fn().mockResolvedValue({
    response: new Response(null, { status: 400 }), error: { error: { fields: { archived: 'invalid' } } },
  }))
  mount()
  await vi.waitFor(() => expect(button('New state')).toBeTruthy())
  await click('New state')
  await enter(inputs()[0]!, 'Review')
  await enter(inputs()[1]!, 'Checking')
  await enter(root.querySelector('select')!, 'in_progress')
  await submit()
  expect(post.mock.calls[0]![1].body).toEqual({ category: 'in_progress', name: 'Review', customerName: 'Checking', archived: false })
  await vi.waitFor(() => {
    expect(root.querySelector('dialog')).toBeNull()
    expect(button('Edit: Submitted').disabled).toBe(false)
  })
  await click('Edit: Submitted')
  root.querySelector<HTMLInputElement>('input[type=checkbox]')!.click()
  await submit()
  await vi.waitFor(() => expect(document.activeElement?.textContent).toContain('still needs this state'))
})

it('names all six log actions and translates built-in field names', async () => {
  const entries = ['type', 'field', 'state'].flatMap(kind => ['added', 'changed'].map(change => ({
    id: kind + change, action: `ticket_${kind}_${change}`, changes: [], source: 'app', at: 1700000000,
    label: kind === 'field' ? '_default_description_' : 'Review',
  })))
  vi.spyOn(api, 'GET').mockImplementation(vi.fn().mockResolvedValue({ data: { admins: [], entries } }))
  document.body.append(root)
  app = createApp(LogList).use(i18n)
  app.component('RouterLink', {})
  app.mount(root)
  await vi.waitFor(() => expect(root.querySelectorAll('[data-action]')).toHaveLength(6))
  expect(root.textContent).toContain('Ticket field changed: Description')
  expect(root.textContent).not.toContain('logAction.')
  expect(root.textContent).not.toContain('_default_')
})

it.each(['de', 'fr', 'he', 'pt-BR'])('uses the customer wording and translated built-ins in %s', async language => {
  await loadLanguage(language)
  i18n.global.locale.value = language
  mount([repair])
  const { t } = i18n.global
  await vi.waitFor(() => expect(root.textContent).toContain(t('export.ticketWaiting')))
  expect(root.textContent).toContain(t('tickets.waiting_on_customer'))
  await click(t('action.edit') + ': Repair')
  expect(root.querySelector('section fieldset legend')?.textContent).toBe(t('help.articleTitle'))
  expect(root.innerHTML).not.toContain('_default_')
})

it('includes both built-ins in the field limit and checks the emoji as characters', async () => {
  const put = vi.fn().mockResolvedValue(ok)
  vi.spyOn(api, 'PUT').mockImplementation(put)
  mount([{ ...repair, fields: Array.from({ length: 100 }, (_, i) => ({
    ...repair.fields[0]!, id: String(i), builtIn: i < 2, name: i === 0 ? '_default_title_' : i === 1 ? '_default_description_' : 'Field ' + i,
  })) }])
  await vi.waitFor(() => expect(button('Edit: Repair')).toBeTruthy())
  await click('Edit: Repair')
  expect(button('Add field')).toBeUndefined()
  expect(button('Archive: Description')).toBeUndefined()
  await click('Archive: Field 99')
  expect(button('Add field')).toBeTruthy()
  await enter(inputs()[1]!, '🔧'.repeat(33))
  await submit()
  expect(document.activeElement).toBe(inputs()[1])
  await enter(inputs()[1]!, '🔧'.repeat(32))
  await submit()
  expect(put).toHaveBeenCalledOnce()
})
