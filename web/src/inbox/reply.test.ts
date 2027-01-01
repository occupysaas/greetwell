import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick } from 'vue'
import { i18n } from '../i18n'
import { createPinia } from 'pinia'
import { ada, fromContact, inboxItem, newPart, seed } from '../../mock/data'
import { start, end } from '../live/connection'
import { useSessionStore } from '../stores/session'
import ConversationView from './ConversationView.vue'

afterEach(() => {
  end()
  vi.unstubAllGlobals()
})

async function open(initial: 'email' | 'chat', conflict = false) {
  const state = seed()
  const conversation = state.conversations[0]!
  const item = inboxItem(conversation, state.contacts, state.teams, [], [])
  item.goes = initial
  if (initial === 'email') item.contacts.push({ id: '2', name: 'Robin', email: null })
  let signal: (kind: string, id: string) => void
  vi.stubGlobal('EventSource', class {
    onmessage?: (event: { data: string }) => void
    constructor() {
      signal = (kind, id) => this.onmessage?.({ data: JSON.stringify({ kind, id }) })
    }
    close() {}
  })
  start(async () => {})
  const replies: unknown[] = []
  const presence: unknown[] = []
  vi.stubGlobal('fetch', async (request: Request) => {
    const path = new URL(request.url).pathname
    if (path.endsWith('/inbox/101')) return Response.json(item)
    if (path.endsWith('/conversations/101')) return Response.json(conversation)
    if (request.method === 'PUT') presence.push(await request.json())
    if (request.method === 'POST') {
      expect(request.url).toContain('/inbox/101/replies')
      replies.push(await request.json())
      if (conflict && replies.length === 1) {
        item.goes = 'chat'
        return Response.json({ error: { code: 'goes_elsewhere', message: 'Changed' } }, { status: 409 })
      }
    }
    return Response.json({ people: [], colleagues: [] })
  })
  const root = document.createElement('div')
  const app = createApp(ConversationView, { id: '101', me: '1', teammates: [], teams: [] })
  const pinia = createPinia()
  app.use(pinia)
  useSessionStore(pinia).user = ada
  document.body.append(root)
  app.component('RouterLink', {}).use(i18n).mount(root)
  const area = await vi.waitFor(() => {
    const field = root.querySelector('textarea')
    expect(field).toBeTruthy()
    return field!
  })
  function type(text: string) {
    area.value = text
    area.dispatchEvent(new Event('input'))
  }
  const send = () => area.closest('form')!.dispatchEvent(new Event('submit'))
  function message() {
    conversation.conversation_parts.conversation_parts.push(newPart(1014, 'comment', '<p>More</p>', fromContact(state.contacts[0]!), 100))
    signal('conversation', '101')
  }
  function close() {
    app.unmount()
    root.remove()
  }
  return { root, area, type, send, item, signal: signal!, replies, presence, message, close }
}

it.each(['chat', 'email'] as const)('requires agreement after a live change from %s', async (from) => {
  const f = await open(from)
  const labels = { chat: 'Goes to the website chat', email: 'Goes by email' }
  expect(f.root.textContent).toContain(labels[from])
  f.type('Draft')
  await nextTick()
  f.item.goes = from === 'chat' ? 'email' : 'chat'
  f.signal('typing', '101:1')
  await nextTick()
  expect([...f.root.querySelectorAll('[aria-live=polite]')].some((el) => el.textContent?.includes('is typing'))).toBe(true)
  if (from === 'email') expect(f.root.textContent).toContain('A visitor is typing')
  f.message()
  await vi.waitFor(() => expect(f.root.textContent).toContain(labels[f.item.goes!]))
  expect(f.root.textContent).not.toContain('is typing')
  expect(f.root.textContent).toContain('destination changed')
  f.send()
  await nextTick()
  expect(f.replies).toEqual([])
  f.root.querySelector<HTMLInputElement>('input[type=checkbox]')!.click()
  f.send()
  await vi.waitFor(() => expect(f.replies).toEqual([{ text: 'Draft', files: [], goes: f.item.goes }]))
  f.close()
})

it('keeps files and text through a conflict and retries after agreement', async () => {
  const f = await open('email', true)
  f.type('Draft')
  const input = f.root.querySelector<HTMLInputElement>('input[type=file]')!
  Object.defineProperty(input, 'files', { value: [new File(['x'], 'a.txt', { type: 'text/plain' })] })
  input.dispatchEvent(new Event('change'))
  f.send()
  await vi.waitFor(() => expect(f.root.textContent).toContain('destination changed'))
  expect(f.root.textContent?.match(/destination changed/g)).toHaveLength(1)
  expect(f.area.value).toBe('Draft')
  expect(f.root.textContent).toContain('a.txt')
  expect(f.root.textContent).toContain('Goes to the website chat')
  f.root.querySelector<HTMLInputElement>('input[type=checkbox]')!.click()
  f.send()
  const files = [{ name: 'a.txt', content_type: 'text/plain', data: 'eA==' }]
  await vi.waitFor(() => expect(f.replies).toEqual(['email', 'chat'].map((goes) => ({ goes, text: 'Draft', files }))))
  f.close()
})

it('signals only a selected reply with text even while a note stays dirty', async () => {
  const f = await open('chat')
  const tabs = f.area.closest('form')!.querySelectorAll<HTMLButtonElement>('button[aria-pressed]')
  tabs[1]!.click()
  await nextTick()
  f.type('Private')
  await vi.waitFor(() => expect(f.presence.at(-1)).toMatchObject({ doing: 'writing' }))
  expect(f.presence.at(-1)).not.toHaveProperty('toCustomer')
  tabs[0]!.click()
  await nextTick()
  f.type('Answer')
  await vi.waitFor(() => expect(f.presence.at(-1)).toMatchObject({ toCustomer: true }))
  tabs[1]!.click()
  await vi.waitFor(() => expect(f.presence.at(-1)).not.toHaveProperty('toCustomer'))
  tabs[0]!.click()
  await vi.waitFor(() => expect(f.presence.at(-1)).toMatchObject({ toCustomer: true }))
  f.type('')
  await vi.waitFor(() => expect(f.presence.at(-1)).not.toHaveProperty('toCustomer'))
  f.close()
})
