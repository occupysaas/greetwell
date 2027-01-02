// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { mountWidget, type WidgetInstance } from '../src/widget'
import { resolveSettings } from '../src/settings'
import { MESSAGES, SUPPORTED_LOCALES } from '../src/i18n'

const baseUrl = 'https://support.example.com'
const tick = () => vi.advanceTimersByTimeAsync(0)
let widget: WidgetInstance
let root: ShadowRoot
let chat: { id: string, preview: string, unread: boolean, closed: boolean }
let away: { away: boolean, email: boolean, back?: string }
let address: { ask: boolean, typed?: string }
let page: { messages: object[], older?: boolean, newer?: boolean, firstUnread?: string }
let send: () => Promise<Response>
const posts: { path: string, body: Record<string, unknown> }[] = []
const sent = () => posts.filter(p => ['chats', 'chats/4/messages'].includes(p.path))
const answer = (id: string) => ({ id, from: 'team', name: 'Sam', at: 1, kind: 'text', text: 'Hello ' + id, files: [] })
const find = <T extends HTMLElement = HTMLElement>(selector: string) => root.querySelector<T>(selector)!
const button = (label: string) => [...root.querySelectorAll('button')].find(b =>
  b.textContent.includes(label) || b.getAttribute('aria-label') === label)!
const body = () => find('.gw-body').textContent
function write(text: string) {
  const field = find<HTMLTextAreaElement>('textarea')
  field.value = text
  field.dispatchEvent(new Event('input'))
  return field
}

beforeEach(() => {
  vi.useFakeTimers()
  chat = { id: '4', preview: 'Order', unread: true, closed: false }
  away = { away: false, email: true }
  address = { ask: true }
  page = { messages: [answer('2')] }
  send = async () => Response.json({ chat, message: { ...answer('8'), from: 'me', text: 'Hi', sentId: sent().at(-1)?.body.sentId } })
  vi.stubGlobal('fetch', async (url: string, init: RequestInit = {}) => {
    const path = url.split('/widget/')[1]!
    if (init.method === 'POST') {
      posts.push({ path, body: JSON.parse(String(init.body ?? '{}')) })
      if (path === 'visitor') return Response.json({ secret: 'gwv_fake' }, { status: 201 })
      if (path === 'chats' || path.endsWith('messages')) return send()
      return new Response(null, { status: 204 })
    }
    if (init.method === 'DELETE') return new Response(null, { status: 500 })
    if (path === 'live') return new Response(new ReadableStream())
    if (path === 'away') return Response.json(away)
    if (path === 'unread') return Response.json({ chats: true, unread: chat.unread })
    if (path === 'chats') return Response.json({ chats: [chat], address, more: false })
    if (path.startsWith('files/')) return new Response(new Blob(['x'], { type: path === 'files/1' ? 'image/png' : 'text/html' }))
    if (path.startsWith('chats/4')) return Response.json({ chat, away, ...page })
    return Response.json({ kind: new Headers(init.headers).get('Authorization') === 'Bearer a.b.c' ? 'user' : 'anonymous' })
  })
})

async function start(mode: 'new' | 'past' | 'user' = 'past') {
  if (mode === 'past') localStorage.setItem('greetwell.visitor:' + baseUrl, 'gwv_fake')
  widget = mountWidget(resolveSettings({ server: {}, greetwellSettings: { baseUrl, userJwt: mode === 'user' ? 'a.b.c' : undefined } }))
  root = widget.shadow
  await tick()
  widget.open()
  await tick()
}
async function enter() {
  await start()
  button('Order').click()
  await tick()
}
afterEach(() => {
  widget?.destroy()
  posts.length = 0
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
  sessionStorage.clear()
  localStorage.clear()
})

it.each(['Order', 'New message'])('flags a late failure beside %s and offers the original retry', async label => {
  const pending = Promise.withResolvers<Response>()
  send = () => pending.promise
  await start()
  expect(body()).toContain('Past chats')
  expect(find('.gw-title').textContent).toBe('Support')
  button(label).click()
  await tick()
  expect(find('.gw-title').textContent).toBe('Chat')
  expect(root.activeElement).toBe(find('textarea'))
  write('Keep me')
  button('Send').click()
  expect(body()).toContain('Sending')
  button('Back').click()
  expect(root.activeElement).toBe(button(label))
  pending.reject(Error())
  await tick()
  expect(button(label).textContent).toContain('Not sent')
  button(label).click()
  await tick()
  expect(body()).toContain('Keep me')
  button('Try again').click()
  await tick()
  expect(sent()).toHaveLength(2)
  expect(sent()[1]).toEqual(sent()[0])
})

it('shows only the newest choices and keeps announced messages in place', async () => {
  chat.closed = true
  page.messages = [
    { ...answer('1'), options: [{ id: 'a', text: 'Old' }] },
    { ...answer('2'), kind: 'removed' }, { ...answer('3'), kind: 'email' },
    { ...answer('4'), at: 200000, html: '<b>Hello</b>', options: [{ id: 'b', text: 'Yes' }] },
  ]
  await enter()
  const log = find('[role=log]')
  expect(log.textContent).toContain('Sam')
  expect(log.querySelectorAll('time').length).toBeGreaterThanOrEqual(4)
  expect([...log.querySelectorAll('.gw-day')].filter(day => day.textContent)).toHaveLength(2)
  expect(body()).toContain('Answered by email')
  expect(body()).toContain('Message removed')
  expect(body()).not.toContain('Hello 3')
  expect(body()).toContain('Chat closed')
  expect(button('Old')).toBeUndefined()
  const first = log.querySelector('b')
  expect(first?.textContent).toBe('Hello')
  button('Yes').click()
  await tick()
  expect(sent()[0]?.body.choice).toBe('b')
  expect(log.querySelector('b')).toBe(first)
  expect(log.textContent?.match(/Hi/g)).toHaveLength(1)
})

it.each(['answer', 'state'])('marks only a visible %s and clears both dots at the end', async kind => {
  const last = kind === 'state' ? change('3', 'resolved') : answer('3')
  page = { firstUnread: '2', messages: [answer('1'), answer('2'), last] }
  // happy-dom has no layout. Give each row one viewport.
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    const top = this.dataset.id ? (+this.dataset.id - 1) * 100 - find('[role=log]').scrollTop : 0
    return new DOMRect(0, top, 100, 100)
  })
  await start()
  const launcher = find('.gw-launcher')
  expect(launcher.getAttribute('aria-label')).toMatch(/unread/i)
  expect(launcher.querySelector('.gw-dot')).toBeTruthy()
  expect(button('Order').querySelector('.gw-dot')).toBeTruthy()
  button('Order').click()
  await tick()
  const log = find('[role=log]')
  expect(log.scrollTop).toBe(100)
  const seen = () => posts.filter(p => p.path.endsWith('/seen')).map(p => p.body.message)
  expect(seen()).toEqual(['2'])
  expect(launcher.querySelector('.gw-dot')).toBeTruthy()
  log.scrollTop = 200
  log.dispatchEvent(new Event('scroll'))
  await tick()
  expect(seen()).toEqual(['2', '3'])
  expect(launcher.querySelector('.gw-dot')).toBeNull()
  expect(launcher.getAttribute('aria-label')).not.toMatch(/unread/i)
  button('Back').click()
  expect(button('Order').querySelector('.gw-dot')).toBeNull()
})

it('anchors prepended history and follows new messages only from the end', async () => {
  page.older = true
  await enter()
  const log = find('[role=log]')
  Object.defineProperties(log, {
    scrollHeight: { get: () => log.querySelectorAll('[data-id]').length * 100 },
    clientHeight: { value: 50 },
  })
  const original = log.querySelector('[data-id="2"]')
  page = { messages: [answer('1')] }
  log.scrollTop = 0
  log.dispatchEvent(new Event('scroll'))
  await tick()
  expect(log.textContent).toContain('Hello 1')
  expect(log.scrollTop).toBe(100)
  expect(log.querySelector('[data-id="2"]')).toBe(original)
  page.messages = ['1', '2', '3'].map(answer)
  document.dispatchEvent(new Event('visibilitychange'))
  await tick()
  expect(log.scrollTop).toBe(100)
  log.scrollTop = 250
  page.messages.push(answer('4'))
  document.dispatchEvent(new Event('visibilitychange'))
  await tick()
  expect(log.scrollTop).toBeGreaterThanOrEqual(350)
})

it('loads only near pictures and retries chosen downloads as bytes', async () => {
  const blobs: Blob[] = []
  const requests: string[] = []
  const downloads: string[] = []
  const original = fetch
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
    if (url.includes('/files/')) {
      requests.push(url.split('/').at(-1)!)
      if (requests.length === 1) return Promise.resolve(new Response(null, { status: 500 }))
    }
    return original(url, init)
  })
  let near!: () => void
  vi.stubGlobal('IntersectionObserver', class {
    constructor(private callback: (entries: object[]) => void, readonly options: IntersectionObserverInit) {}
    observe(target: Element) {
      near = () => {
        expect(this.options.root).toBe(find('[role=log]'))
        this.callback([{ target, isIntersecting: true }])
      }
    }
    unobserve() {}
    disconnect() {}
  })
  vi.spyOn(URL, 'createObjectURL').mockImplementation(blob => 'blob:' + blobs.push(blob as Blob))
  const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
    downloads.push(this.download)
    expect(blobs[Number(this.href.slice(5)) - 1]?.type).toBe('application/octet-stream')
  })
  page.messages = [{ ...answer('2'), files: [
    { id: '1', name: 'photo', type: 'image/png', size: 20 },
    { id: '2', name: '<svg>', type: 'text/html', size: 42 },
  ] }]
  await enter()
  expect(requests).toEqual([])
  expect(button('<svg>').textContent).toContain('42')
  button('<svg>').click()
  await tick()
  expect(downloads).toEqual([])
  button('<svg>').click()
  await tick()
  expect(downloads).toEqual(['<svg>'])
  near()
  await tick()
  expect(find<HTMLImageElement>('img').src).toMatch(/^blob:/)
  find('img').dispatchEvent(new Event('error'))
  button('photo').click()
  await tick()
  expect(downloads).toEqual(['<svg>', 'photo'])
  expect(requests).toEqual(['2', '2', '1', '1'])
  expect(revoke.mock.calls).toEqual([['blob:2']])
  await vi.advanceTimersByTimeAsync(59999)
  expect(revoke).toHaveBeenCalledOnce()
  await vi.advanceTimersByTimeAsync(1)
  expect(revoke).toHaveBeenCalledTimes(blobs.length)
  button('<svg>').click()
  await tick()
  expect(revoke).not.toHaveBeenCalledWith('blob:4')
  widget.destroy()
  expect(revoke).toHaveBeenCalledWith('blob:4')
})

it('accepts picker, paste and drop, rejecting excess size, total and count before submission', async () => {
  await start('new')
  const picker = find<HTMLInputElement>('input[type=file]')
  const click = vi.spyOn(picker, 'click')
  button('Attach files').click()
  expect(click).toHaveBeenCalled()
  Object.defineProperty(picker, 'files', { value: [new File(['a'], 'one')] })
  picker.dispatchEvent(new Event('change'))
  function transfer(type: string, files: File[]) {
    find('textarea').dispatchEvent(Object.assign(new Event(type, { bubbles: true }), {
      [type === 'paste' ? 'clipboardData' : 'dataTransfer']: { files },
    }))
  }
  transfer('paste', [new File(['b'], 'two')])
  transfer('drop', [new File(['c'], 'three')])
  const big = new File([], 'excess')
  Object.defineProperty(big, 'size', { value: 11 << 20, configurable: true })
  transfer('drop', [big])
  expect(body()).not.toContain('excess')
  Object.defineProperty(big, 'size', { value: 9 << 20 })
  transfer('drop', [big, big, big])
  expect(body()).not.toContain('excess')
  transfer('drop', Array(8).fill(new File([], 'excess')))
  expect(body()).not.toContain('excess')
  button('Send').click()
  await tick()
  expect(sent()[0]?.body.files).toMatchObject([{ name: 'one' }, { name: 'two' }, { name: 'three' }])
})

it('offers optional email while away and saves it with the first message', async () => {
  vi.setSystemTime(new Date('2030-05-05T09:00:00Z'))
  away = { away: true, back: '2030-05-06T09:00:00Z', email: true }
  await start('new')
  widget.setLanguage('fr')
  const back = new Date(away.back!)
  const day = back.toLocaleDateString('fr', { weekday: 'long' })
  const time = back.toLocaleTimeString('fr', { hour: '2-digit', minute: '2-digit' })
  expect(body()).toContain('Retour ' + day + ' à ' + time)
  widget.setLanguage('en')
  const email = find<HTMLInputElement>('input[type=email]')
  expect(email.required).toBe(false)
  email.value = 'a@example.com'
  write('Hi')
  button('Send').click()
  await tick()
  expect(posts.find(p => p.path === 'visitor/email')?.body).toEqual({ email: 'a@example.com' })
  expect(body()).toContain('a@example.com')
  button('Change').click()
  expect(find('input[type=email]')).toBeTruthy()
})

it.each(['ask', 'email'])('hides the field when %s is false', async key => {
  away.away = true
  if (key === 'ask') address.ask = false
  else away.email = false
  await enter()
  expect(find('input[type=email]')).toBeNull()
})

it('opens directly for writing, asks after sending and isolates keyboard events', async () => {
  await start('new')
  expect(find('input[type=email]')).toBeNull()
  const field = write('Hi')
  const shortcut = vi.fn()
  for (const type of ['keydown', 'keypress', 'keyup']) {
    document.addEventListener(type, shortcut)
    field.dispatchEvent(new KeyboardEvent(type, { key: '/', bubbles: true, composed: true }))
    document.removeEventListener(type, shortcut)
  }
  expect(shortcut).not.toHaveBeenCalled()
  function enter(init: KeyboardEventInit) {
    return field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true, ...init }))
  }
  expect(enter({ isComposing: true })).toBe(true)
  expect(enter({ shiftKey: true })).toBe(true)
  await tick()
  expect(sent()).toHaveLength(0)
  expect(enter({})).toBe(false)
  await tick()
  expect(sent()).toHaveLength(1)
  expect(find('input[type=email]')).toBeTruthy()
  field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, composed: true }))
  expect(root.activeElement).toBe(find('.gw-launcher'))
})

it('asks before forgetting, cancels, and reports a failed server deletion', async () => {
  await start()
  button('Forget this device').click()
  expect(body()).toContain('?')
  button('Cancel').click()
  expect(localStorage.length).toBe(1)
  button('Forget this device').click()
  button('Forget this device').click()
  await tick()
  expect(localStorage.length).toBe(0)
  expect(body()).toContain('server')
  expect(body()).not.toContain('Order')
})

it('never offers signed-in users device forgetting', async () => {
  await start('user')
  expect(body()).toContain('Order')
  expect(button('Forget this device')).toBeUndefined()
})

it.each(['visitor_unknown', 'blocked'])('handles %s without silently forwarding text', async code => {
  await enter()
  send = async () => Response.json({ error: { message: code } }, { status: code === 'blocked' ? 403 : 401 })
  write('Keep this')
  button('Send').click()
  await tick()
  if (code === 'blocked') {
    expect(body()).toBe('Chat is unavailable.')
    expect(find('textarea')).toBeNull()
  } else {
    expect(body()).toContain('Keep this')
    expect(body()).toContain('device')
    button('New message').click()
    await tick()
    expect(find<HTMLTextAreaElement>('textarea').value).toBe('')
    expect(sent()).toHaveLength(1)
  }
})

it.each(SUPPORTED_LOCALES)('has all message labels and a working composer in %s', async code => {
  await start('new')
  widget.setLanguage(code)
  expect(Object.keys(MESSAGES[code]).sort()).toEqual(Object.keys(MESSAGES.en).sort())
  expect(find('textarea').getAttribute('aria-label')).toBeTruthy()
  expect(find('.gw-root').dir).toBe(code === 'he' ? 'rtl' : 'ltr')
})

it('does not cancel email when only the edge of the next row is visible', async () => {
  page = { firstUnread: '2', messages: [answer('2'), answer('3')] }
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    return new DOMRect(0, this.dataset.id === '3' ? 99 : 0, 100, 100)
  })
  await enter()
  expect(posts.filter(p => p.path.endsWith('/seen')).map(p => p.body.message)).toEqual(['2'])
  expect(find('.gw-launcher .gw-dot')).toBeTruthy()
})

it('keeps the scroll anchor if the visitor moves while older messages load', async () => {
  page.older = true
  await enter()
  const log = find('[role=log]')
  Object.defineProperties(log, {
    scrollHeight: { get: () => log.querySelectorAll('[data-id]').length * 100 },
    clientHeight: { value: 50 },
  })
  const original = log.querySelector('[data-id="2"]')
  page = { messages: [answer('1')] }
  log.scrollTop = 0
  log.dispatchEvent(new Event('scroll'))
  log.scrollTop = 15
  await tick()
  expect(log.scrollTop).toBe(115)
  expect(log.querySelector('[data-id="2"]')).toBe(original)
})

it('keeps typed text on loss during refresh and never submits it on Enter', async () => {
  await enter()
  const field = write('Not ready')
  vi.stubGlobal('fetch', async () => Response.json({ error: { message: 'visitor_unknown' } }, { status: 401 }))
  document.dispatchEvent(new Event('visibilitychange'))
  await tick()
  expect(field.value).toBe('Not ready')
  expect(field.readOnly).toBe(true)
  field.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
  await tick()
  expect(field.value).toBe('Not ready')
  expect(body()).toContain('device')
})

it('keeps email for an away message if the visitor goes back during the send', async () => {
  away.away = true
  await start('new')
  find<HTMLInputElement>('input[type=email]').value = 'return@example.com'
  write('Hi')
  button('Send').click()
  button('Back').click()
  await tick()
  expect(posts.find(p => p.path === 'visitor/email')?.body).toEqual({ email: 'return@example.com' })
})

it('shows typing, expiry and a retry time without exposing raw errors', async () => {
  let stream!: ReadableStreamDefaultController
  const original = fetch
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) => url.endsWith('/live')
    ? Promise.resolve(new Response(new ReadableStream({ start(c) { stream = c } }))) : original(url, init))
  await enter()
  stream.enqueue(new TextEncoder().encode('data: {"kind":"typing","chat":"4","name":"Sam","typing":true}\n\n'))
  await tick()
  expect(body()).toContain('Sam is typing')
  await vi.advanceTimersByTimeAsync(30000)
  expect(body()).not.toContain('Sam is typing')
  send = async () => new Response('raw error', { status: 429, headers: { 'Retry-After': '60' } })
  write('Try later')
  button('Send').click()
  await tick()
  expect(body()).toContain(new Date(Date.now() + 60000).toLocaleTimeString('en'))
  expect(body()).toContain('Try later')
  expect(body()).not.toContain('raw error')
})

it('keeps oversized text for editing and sends no request', async () => {
  await start('new')
  const field = write('x'.repeat(10001))
  button('Send').click()
  await tick()
  expect(field.value).toHaveLength(10001)
  expect(body()).toContain('10,000')
  expect(sent()).toHaveLength(0)
})

it('waits for address permission when restoring an open chat', async () => {
  sessionStorage.setItem('greetwell.chat:' + baseUrl, JSON.stringify({ open: true, id: '4' }))
  const list = Promise.withResolvers<Response>()
  const original = fetch
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) => url.endsWith('/chats') ? list.promise : original(url, init))
  await start()
  expect(body()).toContain('Hello 2')
  expect(find('input[type=email]')).toBeNull()
  list.resolve(Response.json({ chats: [chat], address: { ask: false }, more: false }))
  await tick()
  expect(find('input[type=email]')).toBeNull()
})

const refresh = async () => {
  document.dispatchEvent(new Event('visibilitychange'))
  await tick()
}
const expired = () => Response.json({ error: { message: 'visitor_unknown' } }, { status: 401 })

it.each(['chats', 'unread', 'missing'])('clears stale visitor history on %s and keeps new text', async source => {
  await start()
  button('New message').click()
  write('still here')
  const original = fetch
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) =>
    url.endsWith('/' + source) ? Promise.resolve(expired()) : original(url, init))
  if (source === 'missing') localStorage.clear()
  if (source === 'unread') {
    widget.close()
    await vi.advanceTimersByTimeAsync(60000)
    widget.open()
  }
  await refresh()
  expect(find('.gw-launcher .gw-dot')).toBeNull()
  expect(find<HTMLTextAreaElement>('textarea').value).toBe('still here')
  expect(find<HTMLTextAreaElement>('textarea').readOnly).toBe(false)
  button('Back').click()
  expect(body()).not.toContain('Order')
})

it('opens directly for writing when the first list reports an expired visitor', async () => {
  const original = fetch
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) =>
    url.endsWith('/chats') ? Promise.resolve(expired()) : original(url, init))
  await start()
  expect(find<HTMLTextAreaElement>('textarea').readOnly).toBe(false)
  expect(body()).not.toContain('device')
})

it('restores an open chat without focusing anything in the widget', async () => {
  sessionStorage.setItem('greetwell.chat:' + baseUrl, JSON.stringify({ open: true, id: '4' }))
  const outside = document.body.appendChild(document.createElement('input'))
  outside.focus()
  const blur = vi.fn()
  outside.onblur = blur
  await start()
  expect(body()).toContain('Hello 2')
  expect(blur).not.toHaveBeenCalled()
  expect(document.activeElement).toBe(outside)
  outside.remove()
})

it('announces only new arrivals, never history, rebuilds or repeated notices', async () => {
  page.older = true
  await enter()
  const log = find('[role=log]')
  expect(log.getAttribute('aria-live')).toBe('off')
  const live = find('.gw-body [aria-live=polite]')
  expect(live.textContent).toBe('')
  page = { messages: [answer('1')] }
  log.scrollTop = 0
  log.dispatchEvent(new Event('scroll'))
  await tick()
  expect(live.textContent).toBe('')
  page.messages = ['1', '2', '3'].map(answer)
  await refresh()
  expect(live.textContent).toContain('Hello 3')
  expect(live.textContent).not.toContain('Hello 2')
  const announcement = live.firstChild
  widget.setLanguage('fr')
  write('x'.repeat(10001))
  find('.gw-send').click()
  const notice = find('.gw-card').firstChild
  expect(notice).toBeTruthy()
  await refresh()
  expect(live.firstChild).toBe(announcement)
  expect(find('.gw-card').firstChild).toBe(notice)
})

function drop(files = [new File(['a'], 'draft.txt')]) {
  find('textarea').dispatchEvent(Object.assign(new Event('drop', { bubbles: true }), {
    dataTransfer: { files },
  }))
}
const offer = { ...answer('2'), options: [{ id: 'a', text: 'Take it' }] }

it('retains choice and removal focus across signals, then returns focus after OK and retry', async () => {
  page.messages = [offer]
  await enter()
  drop()
  for (const name of ['Take it', 'draft.txt']) {
    button(name).focus()
    await refresh()
    expect(root.activeElement).toBe(button(name))
  }
  find<HTMLInputElement>('input[type=email]').value = 'test@example.com'
  button('OK').focus()
  button('OK').click()
  await tick()
  expect(root.activeElement).toBe(find('textarea'))
  send = async () => new Response(null, { status: 500 })
  button('Send').click()
  await tick()
  button('Try again').focus()
  button('Try again').click()
  expect(root.activeElement).toBe(find('textarea'))
})

it('removes the offer during sending and after delivery, returning focus to writing', async () => {
  page.messages = [offer]
  await enter()
  send = async () => Response.json({ chat, message: { ...answer('3'), from: 'me', choice: 'a', sentId: sent()[0]?.body.sentId } })
  button('Take it').focus()
  button('Take it').click()
  expect(button('Take it')).toBeUndefined()
  expect(root.activeElement).toBe(find('textarea'))
  await tick()
  expect(button('Take it')).toBeUndefined()
})

it('separates new and existing drafts and removes them on forget', async () => {
  away.away = true
  await enter()
  write('existing')
  drop()
  find<HTMLInputElement>('input[type=email]').value = 'draft@example.com'
  button('Back').click()
  button('New message').click()
  await tick()
  expect(find<HTMLTextAreaElement>('textarea').value).toBe('')
  write('fresh')
  button('Back').click()
  button('Order').click()
  await tick()
  expect(find<HTMLTextAreaElement>('textarea').value).toBe('existing')
  expect(body()).toContain('draft.txt')
  expect(find<HTMLInputElement>('input[type=email]').value).toBe('draft@example.com')
  button('Back').click()
  button('New message').click()
  await tick()
  expect(find<HTMLTextAreaElement>('textarea').value).toBe('fresh')
  button('Back').click()
  button('Forget this device').click()
  button('Forget this device').click()
  await tick()
  expect(find<HTMLTextAreaElement>('textarea').value).toBe('')
})

it.each(SUPPORTED_LOCALES)('names the date six days away in %s', async code => {
  vi.setSystemTime(new Date('2030-05-01T09:00:00Z'))
  away = { away: true, back: '2030-05-07T09:00:00Z', email: false }
  await start('new')
  widget.setLanguage(code)
  const back = new Date(away.back!)
  expect(body()).toContain(back.toLocaleDateString(code, { weekday: 'long', month: 'long', day: 'numeric' }))
  expect(body()).toContain(back.toLocaleTimeString(code, { hour: '2-digit', minute: '2-digit' }))
})

it.each(['send', 'navigate'])('dismisses local deletion failure on %s', async action => {
  await start()
  button('Forget this device').click()
  button('Forget this device').click()
  await tick()
  expect(body()).toContain('server')
  if (action === 'send') {
    write('Hi')
    button('Send').click()
  } else button('Back').click()
  expect(body()).not.toContain('server')
})

it('sends only the newest visible seen mark', async () => {
  page = { firstUnread: '2', messages: [answer('2'), answer('3')] }
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 100, 100))
  await enter()
  expect(posts.filter(p => p.path.endsWith('/seen')).map(p => p.body.message)).toEqual(['3'])
})

it('lets a signed-in visitor start a new chat after loss', async () => {
  await start('user')
  button('Order').click()
  await tick()
  send = async () => Response.json({ error: { message: 'visitor_unknown' } }, { status: 400 })
  write('Lost')
  button('Send').click()
  await tick()
  button('New message').click()
  await tick()
  expect(find<HTMLTextAreaElement>('textarea').readOnly).toBe(false)
  expect(body()).not.toContain('Lost')
})

it('uses one weekday prefix in the Hebrew return sentence', async () => {
  vi.setSystemTime(new Date('2030-05-01T12:00:00Z'))
  away = { away: true, back: '2030-05-02T12:00:00Z', email: false }
  await start('new')
  widget.setLanguage('he')
  expect(body()).not.toContain('ביום יום')
  expect(body()).toContain('בשעה')
})

it('keeps a failed choice on retry without offering a second choice', async () => {
  page.messages = [offer]
  send = async () => new Response(null, { status: 500 })
  await enter()
  button('Take it').click()
  await tick()
  expect(button('Take it')).toBeUndefined()
  button('Try again').click()
  await tick()
  expect(sent()).toHaveLength(2)
  expect(sent()[0]).toEqual(sent()[1])
})

it('keeps the same choice focused when the chat closes', async () => {
  page.messages = [offer]
  await enter()
  button('Take it').focus()
  chat.closed = true
  await refresh()
  expect(root.activeElement).toBe(button('Take it'))
})

it('follows content and viewport resizing until scrolling up, then returns to the end on send', async () => {
  let resize!: () => void
  const observed = new Set<Element>()
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: () => void) { resize = callback }
    observe(target: Element) { observed.add(target) }
    disconnect() {}
  })
  await enter()
  const log = find('[role=log]')
  let height = 300
  let viewport = 100
  let top = 200
  Object.defineProperties(log, {
    scrollHeight: { get: () => height },
    clientHeight: { get: () => viewport },
    scrollTop: { get: () => top, set: (value: number) => { top = Math.min(value, height - viewport) } },
  })
  log.dispatchEvent(new Event('scroll'))
  height = 500
  resize()
  expect(top).toBe(400)
  expect(observed.has(log)).toBe(true)
  expect(observed.has(log.firstElementChild!)).toBe(true)
  viewport = 80
  resize()
  expect(top).toBe(420)
  // A refresh can run after image layout but before ResizeObserver delivery.
  height = 550
  page.messages.push(answer('3'))
  await refresh()
  resize()
  expect(top).toBe(470)
  // Replacing a file name can briefly shrink the log before the image decodes.
  height = 530
  top = 450
  resize()
  height = 630
  log.dispatchEvent(new Event('scroll'))
  resize()
  expect(top).toBe(550)
  log.scrollTop = 100
  log.dispatchEvent(new Event('scroll'))
  height = 600
  resize()
  expect(top).toBe(100)
  write('Reply')
  button('Send').click()
  expect(top).toBe(520)
  await tick()
})

it('shows option-only offers as plain text even after selection', async () => {
  page.messages = [{ ...offer, text: '', html: '<p></p>', options: [
    { id: 'a', text: 'Yes' }, { id: 'b', text: '<b>No</b>' },
  ] }]
  await enter()
  const bubble = find('.gw-bubble')
  expect(bubble.textContent).toContain('Yes')
  expect(bubble.textContent).toContain('<b>No</b>')
  expect(bubble.querySelector('b')).toBeNull()
  button('Yes').click()
  await tick()
  expect(find('[data-id="2"]').textContent).toContain('<b>No</b>')
})

const documentFile = { id: '2', name: 'Order.pdf', size: 10, type: 'application/pdf' }

it('isolates visitor and teammate text from the Hebrew interface', async () => {
  page.messages = [{ ...offer, text: 'Any news?', files: [documentFile] }]
  await start()
  widget.setLanguage('he')
  function automatic(text: string) {
    expect([...root.querySelectorAll('[dir=auto]')].some(node => node.textContent === text), text).toBe(true)
  }
  automatic('Order')
  button('Order').click()
  await tick()
  expect(find('.gw-root').dir).toBe('rtl')
  expect(find('textarea').dir).toBe('auto')
  for (const text of ['Sam', 'Any news?', 'Take it', 'Order.pdf']) automatic(text)
  drop()
  automatic('draft.txt')
  write('Thanks!')
  find('.gw-send').click()
  automatic('Thanks!')
  expect(find('.gw-mine').dir).toBe('')
  await tick()
})

it('rounds file sizes in bytes, kilobytes and megabytes in the selected language', async () => {
  page.messages = [{ ...answer('2'), files: [10, 1536, 1258291].map((size, i) => ({
    ...documentFile, id: String(i), name: 'File' + i, size,
  })) }]
  await enter()
  expect(button('File0').textContent).toContain('10 B')
  expect(button('File1').textContent).toContain('1.5 KB')
  expect(button('File2').textContent).toContain('1.2 MB')
  widget.setLanguage('fr')
  expect(button('File2').textContent).toContain('1,2 MB')
})

it('announces names, rich blocks and file names separately without timestamps', async () => {
  await enter()
  page.messages.push({ ...answer('3'), text: '', files: [documentFile],
    html: '<p>Let me <b>check</b>.</p>See your order.<ul><li>One</li><li>Two</li></ul>' })
  await refresh()
  expect(find('.gw-body [aria-live=polite]').textContent.replace(/\s+/g, ' ').trim())
    .toBe('Sam Let me check. See your order. One Two Order.pdf')
})

it('uses British formats for English and switches to French formats for French', async () => {
  vi.spyOn(navigator, 'language', 'get').mockReturnValue('en-GB')
  const date = new Date(2030, 4, 7, 23, 26)
  page.messages = [{ ...answer('2'), at: date.getTime() / 1000 }]
  await enter()
  expect(find('time').textContent).toBe('23:26')
  expect(find('.gw-day').textContent).toBe('7 May 2030')
  widget.setLanguage('fr')
  expect(find('.gw-day').textContent).toBe('7 mai 2030')
})

it.each(['Order', 'New message'])('restores a rejected program draft before later edits in %s', async label => {
  await start()
  button(label).click()
  await tick()
  send = async () => Response.json({ error: { message: 'program', fields: { files: '0,2' } } }, { status: 400 })
  const long = 'word '.repeat(1800)
  write(long)
  drop(['run.exe', 'ok.pdf', 'script.sh'].map(name => new File(['x'], name)))
  button('Send').click()
  const field = write('later')
  drop()
  await tick()
  expect(field.value).toBe(long + '\nlater')
  expect(find('[role=log]').textContent).not.toContain(long)
  expect(body()).toContain('Programs can’t be sent. Put it in a ZIP file if the team asked for it.')
  expect(body()).toContain('run.exe')
  expect(body()).toContain('script.sh')
  expect(button('Try again')).toBeUndefined()
  button('Send').click()
  await tick()
  expect(sent()[1]?.body.files).toMatchObject([{ name: 'ok.pdf' }, { name: 'draft.txt' }])
})

it.each([3600, 3601])('keeps text and files for a wait of %i seconds', async seconds => {
  await enter()
  send = async () => new Response(null, { status: 429, headers: { 'Retry-After': String(seconds) } })
  write('keep')
  drop()
  button('Send').click()
  await tick()
  expect(body()).toContain(seconds === 3600 ? 'Try again at ' : 'You’ve reached today’s limit. Try again tomorrow.')
  expect(body()).toContain('keep')
  expect(body()).toContain('draft.txt')
  button('Try again').click()
  await tick()
  expect(sent()[1]).toEqual(sent()[0])
})

it.each(['visitor', 'chats'])('blocks %s until sign-in without offering forget or retry', async path => {
  const fetch = globalThis.fetch
  vi.stubGlobal('fetch', (url: string, init: RequestInit) =>
    url.endsWith('/widget/' + path) && init.method === 'POST' && new Headers(init.headers).get('Authorization') !== 'Bearer a.b.c'
      ? Response.json({ error: { message: 'blocked' } }, { status: 403 }) : fetch(url, init))
  await start('new')
  write('hi')
  button('Send').click()
  await tick()
  widget.close()
  widget.open()
  await tick()
  expect(body()).toBe('Chat is unavailable.')
  expect(button('Forget this device')).toBeUndefined()
  expect(button('Try again')).toBeUndefined()
  widget.destroy()
  await start('user')
  button('Order').click()
  await tick()
  write('hi')
  button('Send').click()
  await tick()
  expect(find('[role=log]').textContent).toContain('Hi')
})

it('keeps late first and existing chat rejections separate across navigation and language changes', async () => {
  await enter()
  send = async () => Response.json({ error: { message: 'program', fields: { files: '0' } } }, { status: 400 })
  for (const text of ['existing', 'first']) {
    write(text)
    drop([new File(['#!'], text + '.pdf')])
    button('Send').click()
    button('Back').click()
    if (text === 'existing') button('New message').click()
  }
  await tick()
  expect(body()).not.toContain('.pdf')
  for (const [label, text] of [['Order', 'existing'], ['New message', 'first']] as const) {
    button(label).click()
    await tick()
    expect(find<HTMLTextAreaElement>('textarea').value).toBe(text)
    expect(body()).toContain(text + '.pdf')
    widget.setLanguage('fr')
    expect(body()).toContain(MESSAGES.fr.program)
    widget.setLanguage('en')
    button('Back').click()
  }
})

it('shows a late first message block even after going back', async () => {
  await start('new')
  send = async () => Response.json({ error: { message: 'blocked' } }, { status: 403 })
  write('hi')
  button('Send').click()
  button('Back').click()
  await tick()
  expect(body()).toBe('Chat is unavailable.')
})

it.each(['redrawn', 'edited', 'hidden'])('keeps the first address after program refusal with the field %s', async mode => {
  away.away = true
  await start('new')
  const pending = Promise.withResolvers<Response>()
  const success = send
  send = () => pending.promise
  const email = () => find<HTMLInputElement>('input[type=email]')
  email().value = 'first@example.com'
  write('Hi')
  drop([new File(['#!'], 'script.sh')])
  button('Send').click()
  await tick()
  async function availability(value: boolean) {
    away.away = value
    document.dispatchEvent(new Event('visibilitychange'))
    await tick()
  }
  const expected = mode === 'redrawn' ? 'first@example.com' : 'new@example.com'
  if (mode === 'hidden') email().value = expected
  await availability(false)
  expect(email()).toBeNull()
  if (mode !== 'hidden') await availability(true)
  if (mode === 'edited') email().value = expected
  pending.resolve(Response.json({ error: { message: 'program', fields: { files: '0' } } }, { status: 400 }))
  await tick()
  if (mode === 'hidden') await availability(true)
  expect(email().value).toBe(expected)
  send = success
  button('Send').click()
  await tick()
  expect(posts.find(p => p.path === 'visitor/email')?.body).toEqual({ email: expected })
})

const change = (id: string, category: string, name: string | null = null) => ({
  id, at: 1, from: 'team', kind: 'state', files: [], state: { category, name },
})

it.each(SUPPORTED_LOCALES)('uses the customer export words for ticket states in %s', async code => {
  const { default: words } = await import(`../../web/src/locales/${code}.json`)
  page.messages = ['submitted', 'in_progress', 'waiting_on_customer', 'resolved'].map((key, i) => change(String(i + 1), key))
  await enter()
  widget.setLanguage(code)
  expect([...root.querySelectorAll('.gw-state')].map(node => node.textContent)).toEqual(
    ['Submitted', 'InProgress', 'Waiting', 'Resolved'].map(key => words['export.ticket' + key]))
})

it('shows long Hebrew ticket names in their own direction in the list and above the log', async () => {
  const name = 'תיקון'.repeat(30)
  const state = change('3', 'resolved', 'הושלם <b>')
  Object.assign(chat, { ticket: { name, state: state.state }, closed: true })
  page.messages.push(state)
  await start()
  function check() {
    expect([...root.querySelectorAll('.gw-ticket bdi[dir=auto]')].map(node => node.textContent)).toEqual([name, state.state.name])
  }
  check()
  button('Order').click()
  await tick()
  check()
  expect(find('.gw-ticket').nextElementSibling).toBe(find('[role=log]'))
  expect(find('.gw-state bdi[dir=auto]').textContent).toBe(state.state.name)
  expect(body()).not.toContain('Chat closed')
  write('Again')
  button('Send').click()
  await tick()
  expect(sent()[0]?.body.text).toBe('Again')
})

it('shows the local state once when the preview is the server language default', async () => {
  Object.assign(chat, { preview: 'Eingereicht', ticket: { name: 'Repair', state: change('1', 'submitted').state } })
  await start()
  expect(button('Repair').textContent.match(/Submitted/g)).toHaveLength(1)
  expect(body()).not.toContain('Eingereicht')
})

it('announces a new state once without an author or an action', async () => {
  await enter()
  page.messages.push({ ...change('3', 'waiting_on_customer'), options: [{ id: 'a', text: 'Choose' }] })
  await refresh()
  const live = find('.gw-body [aria-live=polite]')
  expect(live.textContent).toBe('Waiting on you')
  const announcement = live.firstChild
  await refresh()
  expect(live.firstChild).toBe(announcement)
  page.messages.push(answer('4'))
  await refresh()
  expect(find('[role=log]').textContent).toMatch(/Hello 2.*Waiting on you.*Hello 4/)
  expect(find('.gw-state').closest('button, [role=button]')).toBeNull()
  expect(button('Choose')).toBeUndefined()
})

it('keeps the chat usable across unfamiliar kinds and state categories', async () => {
  const state = change('3', 'constructor')
  Object.assign(chat, { ticket: { name: 'Repair', state: state.state } })
  page.messages = [{ ...answer('1'), kind: 'future' }, state, answer('4')]
  await enter()
  expect(body()).toContain('Repair')
  expect(body()).toContain('Hello 4')
  expect(body()).not.toMatch(/function Object|undefined|Hello 1/)
})
