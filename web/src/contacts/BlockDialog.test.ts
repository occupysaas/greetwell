import { createPinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick, type App } from 'vue'
import { i18n } from '../i18n'
import { useSessionStore } from '../stores/session'
import ContactProfile from './ContactProfile.vue'

let app: App
const root = document.createElement('div')
const dialog = () => root.querySelector<HTMLDialogElement>('dialog[open]')
const box = () => dialog()?.querySelector<HTMLInputElement>('input[type=checkbox]')
const submit = () => dialog()!.querySelector<HTMLButtonElement>('footer button:last-child')!.click()
afterEach(() => {
  app.unmount()
  root.remove()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

async function profile(blocked = false, network: string | null = 'first', write = true) {
  const details = { blocked, network, archived: false, duplicates: [] }
  const posts: unknown[] = []
  const replies: Response[] = []
  vi.stubGlobal('fetch', async (request: Request) => {
    const path = new URL(request.url).pathname
    if (path === '/api/greetwell/1/contacts/5/block' && request.method === 'POST') {
      posts.push(await request.json())
      return replies.shift() ?? new Response(null, { status: 204 })
    }
    if (path === '/api/greetwell/1/contacts/5') return Response.json(details)
    return Response.json({ id: '5', role: 'lead', name: 'Jo Lake', data: [], people: [] })
  })
  const pinia = createPinia()
  vi.spyOn(useSessionStore(pinia), 'may').mockImplementation(right => write && right === 'write_contacts')
  app = createApp(ContactProfile, { id: '5' }).use(pinia).use(i18n)
  app.component('RouterLink', {})
  document.body.append(root)
  app.mount(root)
  await vi.waitFor(() => expect(root.textContent).toContain('Notes'))
  root.querySelector<HTMLButtonElement>('[aria-label="More actions"]')?.click()
  await nextTick()
  const actions = [...root.querySelectorAll<HTMLButtonElement>('[role=menuitem]')]
  return { details, posts, replies, actions, choose: (label = 'Block') => actions.find(a => a.textContent === label)!.click() }
}

it('refreshes the mark on opening and requires fresh consent after a network change', async () => {
  const { details, posts, replies, choose } = await profile()
  details.network = 'second'
  choose()
  await vi.waitFor(() => expect(box()?.checked).toBe(false))
  expect(dialog()?.textContent).toContain('Also stop new visitors from this network for 24 hours')
  expect(dialog()?.textContent).toContain('Others in the same office or on the same mobile network may be stopped too.')
  const escape = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true, bubbles: true })
  box()!.dispatchEvent(escape)
  expect(escape.defaultPrevented).toBe(true)
  box()!.click()
  details.network = 'third'
  replies.push(Response.json({ error: { message: 'network_changed' } }, { status: 409 }))
  submit()
  await vi.waitFor(() => expect(dialog()?.textContent).toContain('This visitor now writes from another network. Check again before you block it.'))
  expect(box()?.checked).toBe(false)
  expect(posts).toEqual([{ network: 'second' }])
  box()!.click()
  replies.push(Response.json({ error: { message: 'other' } }, { status: 409 }))
  submit()
  await vi.waitFor(() => expect(posts).toHaveLength(2))
  expect(box()?.checked).toBe(true)
  submit()
  await vi.waitFor(() => expect(dialog()).toBeNull())
  expect(posts.slice(1)).toEqual([{ network: 'third' }, { network: 'third' }])
})

it.each([null, 'mark'])('can block just the contact with mark %s', async network => {
  const { posts, choose } = await profile(false, network)
  choose()
  await vi.waitFor(() => expect(dialog()?.querySelector<HTMLButtonElement>('footer button:last-child')?.disabled).toBe(false))
  expect(dialog()?.textContent).toContain('messages')
  if (!network) expect(box()).toBeNull()
  submit()
  await vi.waitFor(() => expect(posts).toEqual([{}]))
})

it('offers a separate network action alongside Unblock', async () => {
  const { actions, posts, choose } = await profile(true)
  expect(actions.map(a => a.textContent)).toContain('Unblock')
  choose('Block the network')
  await vi.waitFor(() => expect(dialog()?.querySelector<HTMLButtonElement>('footer button:last-child')?.disabled).toBe(false))
  expect(dialog()?.textContent).toContain('24 hours')
  expect(box()).toBeNull()
  submit()
  await vi.waitFor(() => expect(posts).toEqual([{ network: 'first' }]))
})

it.each([[true, null], [false, 'mark']] as const)('hides network blocking without write access or a mark', async (write, mark) => {
  const { actions } = await profile(true, mark, write)
  expect(actions.map(a => a.textContent)).not.toContain('Block the network')
})

it('ignores backdrop clicks and native cancellation and closes with the X', async () => {
  const { choose, posts } = await profile()
  choose()
  await vi.waitFor(() => expect(box()?.checked).toBe(false))
  dialog()!.click()
  dialog()!.dispatchEvent(new Event('cancel', { cancelable: true }))
  await nextTick()
  expect(dialog()).toBeTruthy()
  dialog()!.querySelector<HTMLButtonElement>('header button')!.click()
  await nextTick()
  expect(dialog()).toBeNull()
  expect(posts).toEqual([])
})
