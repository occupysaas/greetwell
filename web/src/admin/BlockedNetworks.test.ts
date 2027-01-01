import { afterEach, expect, it, vi } from 'vitest'
import { createApp, h, nextTick, type App } from 'vue'
import { showTime } from '../contacts/text'
import { i18n } from '../i18n'
import WidgetSettings from './WidgetSettings.vue'
import LogList from './LogList.vue'

const root = document.createElement('div')
let app: App
afterEach(() => {
  app.unmount()
  vi.unstubAllGlobals()
})

function settings(origins: string[] = []) {
  const lifted: string[] = []
  let failed = false
  vi.stubGlobal('fetch', async (request: Request) => {
    const path = new URL(request.url).pathname
    if (request.method === 'DELETE') lifted.push(path)
    if (path.endsWith('/networks')) {
      if (!failed) {
        failed = true
        throw new Error()
      }
      return Response.json({ hidden: true, networks: lifted.length ? [] : [
        { id: '7', until: 1800000000, blocks: [
          { contact: { id: '5', name: 'Jo Lake' }, by: 'Sam Hill', until: 1799900000 },
          { contact: null, by: 'Pat Lake', until: 1800000000 },
        ] },
      ] })
    }
    return Response.json({ enabled: false, languages: ['en'], position: 'right', allowed_origins: origins, secrets: [], accent_color: '#ffffff', background_color: '#ffffff', horizontal_padding: 20, vertical_padding: 20 })
  })
  app = createApp(WidgetSettings).use(i18n)
  app.component('RouterLink', (props, { slots }) => h('a', { href: props.to }, slots.default?.()))
  app.mount(root)
  return lifted
}

it('retries loading, groups blocks and confirms lifting the whole network', async () => {
  const lifted = settings()
  const button = (text: string) => [...root.querySelectorAll('button')].find(b => !b.closest('dialog') && b.textContent === text)
  await vi.waitFor(() => expect(button('Try again')).toBeDefined())
  button('Try again')!.click()
  await nextTick()
  expect(root.querySelector('[role=status]')?.textContent).toContain('Loading')
  await vi.waitFor(() => expect(root.textContent).toContain('Blocked networks'))
  await vi.waitFor(() => expect(button('Lift')).toBeDefined())
  expect(root.textContent).toContain("A proxy hides where visitors come from, so limits for networks don't work. Name it in GREETWELL_PROXIES.")
  expect(root.querySelector('a[href="/contacts?contact=5"]')?.textContent).toBe('Jo Lake')
  for (const text of ['Deleted contact', 'Sam Hill', 'Pat Lake', showTime(1799900000), showTime(1800000000)]) expect(root.textContent).toContain(text)
  expect(root.querySelectorAll('ul[aria-label="Blocked networks"] button')).toHaveLength(1)
  button('Lift')!.click()
  await vi.waitFor(() => expect(root.querySelector('dialog[open]')?.textContent).toContain('?'))
  expect(lifted).toEqual([])
  root.querySelector<HTMLButtonElement>('dialog[open] footer button:last-child')!.click()
  await vi.waitFor(() => expect(root.textContent).toContain('No network is blocked.'))
  expect(lifted).toEqual(['/api/greetwell/1/widget/networks/7'])
})

it.each([{ origins: [] }, { origins: ['https://shop.example'] }])('warns only with no sites even when off', async ({ origins }) => {
  settings(origins)
  await vi.waitFor(() => expect(root.querySelector('[data-widget-summary]')).toBeTruthy())
  const warning = 'Any website can use your widget. List your sites to change that'
  expect(root.textContent?.includes(warning)).toBe(!origins.length)
  if (!origins.length) {
    const line = [...root.querySelectorAll('p')].find(p => p.textContent === warning)
    expect(line).toBeTruthy()
    expect(line!.closest('.text-muted')).toBeNull()
  } else {
    expect(root.textContent).toContain('Intercom adapter off · 1 allowed website')
  }
  root.querySelector<HTMLButtonElement>('section button')!.click()
  await vi.waitFor(() => expect(root.querySelector('dialog[open] textarea')).toBeTruthy())
})

it('names both network actions in the log', async () => {
  vi.stubGlobal('fetch', async () => Response.json({ entries: ['network_blocked', 'network_unblocked'].map((action, id) => ({ id, action, changes: [], at: 1800000000, source: 'app' })) }))
  app = createApp(LogList).use(i18n)
  app.component('RouterLink', {})
  app.mount(root)
  await vi.waitFor(() => expect(root.textContent).toContain('Network blocked'))
  expect(root.textContent).toContain('Network unblocked')
})
