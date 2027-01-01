// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createIdentity } from '../src/identity'
import { createChat, type Chat } from '../src/chat'
import type { components } from '../../web/src/api/schema'

type Message = components['schemas']['WidgetMessage']
const baseUrl = 'https://support.example.com'
const key = 'greetwell.visitor:' + baseUrl
const tick = (ms = 0) => vi.advanceTimersByTimeAsync(ms)
const tabs: Chat[] = []
const streams = new Map<AbortSignal, ReadableStreamDefaultController<Uint8Array>>()
const calls: { path: string, method: string, bearer: string | null, body?: { sentId?: string, choice?: string } }[] = []
const at = (path: string) => calls.filter(c => c.path === path)
const paths = () => calls.map(c => c.path)
const messages: Message[] = []
const away = { away: true, email: true }
const unknown = () => Response.json({ error: { message: 'visitor_unknown' } }, { status: 401 })
let unread: boolean
let failures: Response[]
let deleted: boolean
let visitors: number

function event(data: object = { kind: 'changed' }) {
  for (const body of streams.values()) body.enqueue(new TextEncoder().encode('data: ' + JSON.stringify(data) + '\n\n'))
}

function tab(userJwt?: string) {
  const identity = createIdentity({ baseUrl, userJwt })
  const chat = createChat({ identity, baseUrl, onChange: vi.fn() })
  tabs.push(chat)
  return chat
}

function hide(hidden: boolean) {
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(hidden)
  document.dispatchEvent(new Event('visibilitychange'))
}

function answer(id: string): Message {
  return { id, from: 'team', at: 1, kind: 'text', text: 'Hello', files: [] }
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('navigator', {})
  unread = deleted = false
  visitors = 0
  failures = []
  vi.stubGlobal('fetch', async (url: string, init: RequestInit = {}) => {
    const path = url.slice(baseUrl.length + '/widget/'.length)
    const body = init.body && JSON.parse(String(init.body))
    const method = init.method ?? 'GET'
    const bearer = new Headers(init.headers).get('Authorization')
    calls.push({ path, method, bearer, body })
    const chat = { id: '4', preview: 'Hi', at: 1, unread, closed: false }
    if (path === 'away') return Response.json(away)
    if (path === 'visitor' && method === 'DELETE') return new Response(null, { status: deleted ? 204 : 500 })
    if (path === 'visitor') return Response.json({ secret: 'gwv_new' + ++visitors }, { status: 201 })
    if (path === 'live') {
      const signal = init.signal!
      signal.addEventListener('abort', () => streams.delete(signal))
      return new Response(new ReadableStream({ start(c) { streams.set(signal, c) } }))
    }
    if (path === 'unread') return Response.json({ chats: !!messages.length, unread })
    if (path === 'chats' && method === 'GET') {
      return Response.json({ chats: messages.length ? [chat] : [], more: false, address: { ask: true } })
    }
    if (path === 'chats' || path === 'chats/4/messages') {
      if (failures.length) return failures.shift()
      const message = { ...answer(String(10 + messages.length)), from: 'me' as const, sentId: body.sentId, text: body.text }
      messages.push(message)
      event()
      return Response.json({ chat, message }, { status: 201 })
    }
    if (path === 'chats/4/seen') {
      unread = false
      event()
      return new Response(null, { status: 204 })
    }
    if (path === 'visitor/email' || path === 'chats/4/typing') return new Response(null, { status: 204 })
    if (path === 'files/7') return new Response('file')
    if (path.startsWith('chats/4')) {
      const page = path.includes('before') ? messages.slice(0, 1) : path.includes('after') ? messages.slice(2)
        : path.includes('from') ? messages.slice(messages.findIndex(m => path.endsWith('=' + m.id))) : messages.length > 1 ? messages.slice(1, 2) : messages
      return Response.json({ chat, messages: page, away, older: page[0] !== messages[0], newer: page.at(-1) !== messages.at(-1) })
    }
    return new Response(null, { status: 404 })
  })
})

afterEach(() => {
  for (const chat of tabs.splice(0)) chat.dispose()
  calls.length = messages.length = 0
  streams.clear()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  vi.useRealTimers()
  localStorage.clear()
  sessionStorage.clear()
})

it('stays idle before writing, checks once for a user without chats and skips hidden minutes', async () => {
  tab()
  await tick(120000)
  expect(calls).toEqual([])
  tab('a.b.c')
  await tick(120000)
  expect(paths()).toEqual(['unread'])
  expect(localStorage.length + sessionStorage.length).toBe(0)
  messages.push(answer('9'))
  unread = true
  const user = tab('x.y.z')
  await tick(60000)
  expect(user.state.unread).toBe(true)
  expect(at('unread')).toHaveLength(3)
  hide(true)
  await tick(120000)
  expect(at('unread')).toHaveLength(3)
  hide(false)
  await tick()
  expect(at('unread')).toHaveLength(4)
})

it('checks a stored secret every minute until opened and resumes on close', async () => {
  localStorage.setItem(key, 'gwv_old')
  const chat = tab()
  await tick(60000)
  expect(paths()).toEqual(['unread', 'unread'])
  chat.opened()
  await tick(60000)
  expect(at('unread')).toHaveLength(2)
  chat.closed()
  await tick(60000)
  expect(at('unread')).toHaveLength(3)
  expect(streams.size).toBe(0)
})

it('replaces the contactless user stream after begin and the first message', async () => {
  const chat = tab('a.b.c')
  chat.opened()
  await tick()
  const old = [...streams.keys()][0]!
  chat.compose()
  chat.send({ text: 'Hello' })
  await tick()
  const writes = calls.filter(c => c.method === 'POST' || c.path === 'live')
  expect(writes.map(c => c.path)).toEqual(['live', 'visitor', 'chats', 'live'])
  expect(old.aborted).toBe(true)
  expect(streams.size).toBe(1)
  expect(chat.state.open).toBe('4')
  expect(chat.state.messages).toHaveLength(1)
})

it('keeps text and files through a 429 and retries the same 128-bit id once', async () => {
  const chat = tab()
  chat.opened()
  await tick()
  expect(chat.state.away).toEqual(away)
  expect(paths()).toEqual(['away'])
  expect(localStorage.length + sessionStorage.length).toBe(0)
  const files = [new File(['a'], 'a.txt', { type: 'text/plain' })]
  failures.push(new Response(null, { status: 429, headers: { 'Retry-After': '42' } }))
  expect(chat.send({ text: 'Keep', files })).toBeUndefined()
  const pending = chat.state.messages[0]!
  expect(pending.status).toBe('sending')
  expect(pending.sentId).toMatch(/^[0-9a-f]{32}$/)
  await tick()
  expect(chat.state.messages[0]).toMatchObject({ status: 'failed', text: 'Keep', files })
  expect(chat.state.problem).toEqual({ code: 'limited', retryAt: Date.now() + 42000 })
  await tick(42000)
  expect(chat.retry(pending.sentId!)).toBeUndefined()
  chat.retry(pending.sentId!)
  await tick()
  expect(at('chats').filter(c => c.method === 'POST').map(c => c.body)).toEqual(Array(2).fill({
    sentId: pending.sentId, text: 'Keep', files: [{ name: 'a.txt', type: 'text/plain', data: 'YQ==' }],
  }))
  expect(chat.state.messages).toHaveLength(1)
  expect(chat.state.messages[0]?.id).toBe('10')
})

it('replaces an unknown visitor only once on a first send', async () => {
  localStorage.setItem(key, 'gwv_old')
  const chat = tab()
  chat.opened()
  await tick()
  failures.push(unknown(), unknown())
  chat.send({ text: 'Keep' })
  await tick()
  expect(at('chats').filter(c => c.method === 'POST').map(c => c.bearer)).toEqual(['Bearer gwv_old', 'Bearer gwv_new1'])
  expect(chat.state.problem?.code).toBe('visitor_unknown')
  expect(chat.state.messages[0]).toMatchObject({ text: 'Keep', status: 'failed' })
})

it.each([true, false])('asks before moving text from an open chat or retry (open %s)', async open => {
  const chat = tab()
  chat.opened()
  if (!open) failures.push(new Response(null, { status: 500 }))
  chat.send({ text: 'First' })
  await tick()
  failures.push(unknown())
  if (open) chat.send({ text: 'Second' })
  else chat.retry(chat.state.messages[0]!.sentId!)
  await tick()
  expect(chat.state.problem?.code).toBe('visitor_unknown')
  expect(chat.state.messages.at(-1)).toMatchObject({ status: 'failed', text: open ? 'Second' : 'First' })
  expect(visitors).toBe(1)
})

async function existing() {
  localStorage.setItem(key, 'gwv_old')
  const chat = tab()
  chat.opened()
  chat.show('4')
  await tick()
  return chat
}

it('reloads from the oldest displayed id, including removals, and pages both ways', async () => {
  messages.push(answer('8'), answer('9'), answer('10'))
  const chat = await existing()
  expect(chat.state.messages.map(m => m.id)).toEqual(['9'])
  chat.older()
  await tick()
  chat.newer()
  await tick()
  expect(paths()).toContain('chats/4?before=9')
  expect(paths()).toContain('chats/4?after=9')
  expect(chat.state.messages.map(m => m.id)).toEqual(['8', '9', '10'])
  messages[0] = { ...answer('8'), kind: 'removed', text: undefined }
  event()
  await tick()
  expect(paths()).toContain('chats/4?from=8')
  expect(chat.state.messages[0]?.text).toBeUndefined()
})

it('delivers once to two tabs and clears unread in both after seeing in one', async () => {
  messages.push(answer('9'))
  unread = true
  const one = await existing()
  sessionStorage.clear()
  const two = await existing()
  one.send({ text: 'Here' })
  await tick()
  for (const chat of [one, two]) {
    expect(chat.state.messages.map(m => m.text)).toEqual(['Hello', 'Here'])
    expect(chat.state.unread).toBe(true)
  }
  two.seen('9')
  await tick()
  for (const chat of [one, two]) expect(chat.state.unread).toBe(false)
})

it('restores just the open id, clears it at shutdown and reconnects after silence', async () => {
  messages.push(answer('9'))
  const chat = await existing()
  expect(sessionStorage.length).toBe(1)
  expect(JSON.parse(sessionStorage.getItem(sessionStorage.key(0)!)!)).toEqual({ open: true, id: '4' })
  chat.dispose()
  const restored = tab()
  await tick()
  expect(restored.state.open).toBe('4')
  await tick(59000)
  messages.push(answer('10'))
  await tick(1000)
  expect(at('live')).toHaveLength(3)
  event()
  await tick()
  expect(restored.state.messages.map(m => m.id)).toEqual(['9', '10'])
  await createIdentity({ baseUrl }).forget()
  expect(sessionStorage.length).toBe(0)
})

it.each([true, false])('forgets locally even if deletion fails (success %s)', async success => {
  messages.push(answer('9'))
  const chat = await existing()
  deleted = success
  expect(await chat.forget()).toBe(success)
  expect(at('visitor')).toHaveLength(success ? 1 : 2)
  expect(localStorage.length + sessionStorage.length).toBe(0)
  expect(chat.state.messages).toEqual([])
  calls.length = 0
  chat.send({ text: 'New' })
  await tick()
  expect(calls.some(c => c.bearer === 'Bearer gwv_old')).toBe(false)
  expect(at('chats')[0]?.bearer).toBe('Bearer gwv_new1')
})

it('works without storage and sends choices, email and authenticated file requests', async () => {
  vi.stubGlobal('localStorage', undefined)
  vi.stubGlobal('sessionStorage', undefined)
  const chat = tab()
  chat.opened()
  chat.send({ text: 'Hi' })
  await tick()
  chat.send({ choice: 'yes' })
  await tick()
  expect(at('chats/4/messages')[0]?.body?.choice).toBe('yes')
  await chat.setAddress('sky@example.org')
  expect(chat.state.address.typed).toBe('sky@example.org')
  expect((await chat.file('7')).size).toBe(4)
  expect(at('files/7')[0]?.bearer).toBe('Bearer gwv_new1')
  await expect(chat.file('8')).rejects.toThrow()
  await chat.forget()
})

it('sends seen only forward while visible and open, and throttles typing until stopped', async () => {
  messages.push(answer('9'), answer('10'))
  const chat = await existing()
  chat.closed()
  chat.seen('10')
  chat.opened()
  hide(true)
  chat.seen('10')
  expect(at('chats/4/seen')).toHaveLength(0)
  hide(false)
  chat.seen('10')
  chat.seen('9')
  chat.seen('10')
  chat.typing(true)
  await tick(4999)
  chat.typing(true)
  expect(at('chats/4/typing')).toHaveLength(1)
  await tick(1)
  chat.typing(true)
  chat.typing(false)
  chat.typing(false)
  await tick()
  expect(at('chats/4/seen').map(c => c.body)).toEqual([{ message: '10' }])
  expect(at('chats/4/typing').map(c => c.body)).toEqual([{ typing: true }, { typing: true }, { typing: false }])
  event({ kind: 'typing', name: 'Sky', chat: '4', typing: true })
  await tick()
  expect(chat.state.typing).toBe('Sky')
  await tick(30000)
  expect(chat.state.typing).toBe('')
})

it('can retry when creating the visitor itself was rate limited', async () => {
  const chat = tab()
  chat.opened()
  await tick()
  const original = fetch
  vi.stubGlobal('fetch', vi.fn(original).mockResolvedValueOnce(
    new Response(null, { status: 429, headers: { 'Retry-After': '60' } }),
  ))
  chat.send({ text: 'Later' })
  await tick()
  expect(chat.state.problem).toEqual({ code: 'limited', retryAt: Date.now() + 60000 })
  await tick(60000)
  chat.retry(chat.state.messages[0]!.sentId!)
  await tick()
  expect(chat.state.messages[0]?.id).toBe('10')
})

it('keeps the original shutdown handle usable after forgetting and writing again', async () => {
  const identity = createIdentity({ baseUrl })
  const chat = createChat({ identity, baseUrl, onChange: vi.fn() })
  tabs.push(chat)
  chat.opened()
  chat.send({ text: 'First' })
  await tick()
  deleted = true
  await chat.forget()
  chat.send({ text: 'Second' })
  await tick()
  expect(sessionStorage.length).toBe(1)
  await identity.forget()
  expect(localStorage.length + sessionStorage.length).toBe(0)
})

it('rejects oversized drafts before creating a visitor and queues rapid sends into one chat', async () => {
  const chat = tab()
  chat.opened()
  chat.send({ text: 'x'.repeat(10001) })
  await tick()
  expect(chat.state.problem?.code).toBe('too_large')
  expect(visitors).toBe(0)
  chat.compose()
  chat.send({ text: 'One' })
  chat.send({ text: 'Two' })
  await tick()
  expect(calls.filter(c => c.method === 'POST').map(c => c.path)).toEqual(['visitor', 'chats', 'chats/4/messages'])
  expect(chat.state.messages.map(m => m.text)).toEqual(['One', 'Two'])
})

it('recovers once from a stale secret on the first attempt without changing sentId', async () => {
  localStorage.setItem(key, 'gwv_old')
  const chat = tab()
  chat.opened()
  await tick()
  failures.push(unknown())
  chat.send({ text: 'One' })
  const sentId = chat.state.messages[0]!.sentId
  await tick()
  expect(chat.state.messages).toMatchObject([{ id: '10', sentId }])
  expect(at('chats').filter(c => c.method === 'POST').map(c => c.body?.sentId)).toEqual([sentId, sentId])
})

it('does not let a stale page erase an acknowledged send', async () => {
  messages.push(answer('9'))
  const chat = await existing()
  const page = Promise.withResolvers<Response>()
  const original = fetch
  vi.stubGlobal('fetch', vi.fn(original).mockReturnValueOnce(page.promise))
  chat.show('4')
  // A proxy may delay the live notification past the response to the POST.
  streams.clear()
  chat.send({ text: 'Sent' })
  await tick()
  page.resolve(Response.json({ messages: [answer('9')], older: false, newer: false, away }))
  await tick()
  expect(chat.state.messages.map(m => m.text)).toEqual(['Hello', 'Sent'])
})

it('keeps a failed reply when returning to its conversation', async () => {
  messages.push(answer('9'))
  const chat = await existing()
  failures.push(new Response(null, { status: 500 }))
  chat.send({ text: 'Try again' })
  await tick()
  const sentId = chat.state.messages.at(-1)?.sentId
  chat.show()
  expect(chat.state.messages).toHaveLength(0)
  chat.show('4')
  await tick()
  expect(chat.state.messages.at(-1)).toMatchObject({ status: 'failed', text: 'Try again', sentId })
  chat.retry(sentId!)
  await tick()
  expect(chat.state.messages.map(m => m.text)).toEqual(['Hello', 'Try again'])
})

// Hold just one request while the visitor navigates or another event arrives.
function hold(path: string, method = 'GET') {
  const original = fetch
  const gate = Promise.withResolvers<Response | undefined>()
  let waiting = true
  vi.stubGlobal('fetch', async (url: string, init: RequestInit = {}) => {
    if (waiting && url.endsWith('/widget/' + path) && (init.method ?? 'GET') === method) {
      waiting = false
      const override = await gate.promise
      if (override) return override
    }
    return original(url, init)
  })
  return (response?: Response) => gate.resolve(response)
}

it('finishes a new draft and its queue off screen without navigating', async () => {
  const chat = tab()
  chat.opened()
  const release = hold('chats', 'POST')
  chat.send({ text: 'One' })
  chat.send({ text: 'Two' })
  await tick()
  chat.show()
  release()
  await tick()
  expect(messages.map(m => m.text)).toEqual(['One', 'Two'])
  expect(at('chats/4/messages')).toHaveLength(1)
  expect(chat.state.chats[0]?.id).toBe('4')
  expect(streams.size).toBe(1)
  expect(chat.state.open).toBeUndefined()
  expect(chat.state.composing).toBe(false)
  expect(chat.state.messages).toEqual([])
})

it('restores failed new messages after leaving the composer', async () => {
  const chat = tab()
  chat.opened()
  const release = hold('chats', 'POST')
  const files = [new File(['x'], 'x.txt')]
  chat.send({ text: 'Keep', files })
  chat.send({ text: 'Also' })
  const ids = chat.state.messages.map(m => m.sentId)
  await tick()
  chat.compose()
  failures.push(new Response(null, { status: 500 }))
  release(new Response(null, { status: 500 }))
  await tick()
  expect(chat.state.messages).toEqual([])
  chat.compose()
  expect(chat.state.messages).toMatchObject([
    { text: 'Keep', files, status: 'failed', sentId: ids[0] },
    { text: 'Also', status: 'failed', sentId: ids[1] },
  ])
})

it('sends queued replies after leaving and keeps only failures on return', async () => {
  messages.push(answer('9'))
  const chat = await existing()
  const release = hold('chats/4/messages', 'POST')
  chat.send({ text: 'First' })
  chat.send({ text: 'Second' })
  await tick()
  chat.show()
  failures.push(new Response(null, { status: 500 }))
  release()
  await tick()
  expect(at('chats/4/messages')).toHaveLength(2)
  chat.show('4')
  await tick()
  expect(chat.state.messages.filter(m => m.status)).toMatchObject([{ text: 'First', status: 'failed' }])
})

it.each([true, false])('serializes refresh and older in either order (refresh first %s)', async first => {
  messages.push(answer('8'), answer('9'))
  const chat = await existing()
  const release = hold('chats/4?' + (first ? 'from' : 'before') + '=9')
  if (first) event()
  else chat.older()
  await tick()
  messages.push(answer('10'))
  if (first) chat.older()
  else event()
  await tick()
  expect(paths().filter(path => path.startsWith('chats/4?'))).toEqual([])
  release()
  await tick()
  expect(chat.state.messages.map(m => m.id)).toEqual(['8', '9', '10'])
})

it.each(['away', 'chats', 'chats/4'])('clears a recovered %s load but keeps write errors', async path => {
  messages.push(answer('9'))
  const chat = await existing()
  const release = hold(path)
  if (path === 'away') chat.show()
  else if (path === 'chats') event()
  else chat.show('4')
  await tick()
  release(new Response(null, { status: 502 }))
  await tick()
  expect(chat.state.problem?.code).toBe('failed')
  hide(true)
  hide(false)
  await tick()
  expect(chat.state.problem).toBeUndefined()
  failures.push(new Response(null, { status: 500 }))
  chat.send({ text: 'Keep' })
  await tick()
  event()
  await tick()
  expect(chat.state.problem?.code).toBe('failed')
})

it('checks unread after closing during seen', async () => {
  messages.push(answer('9'))
  unread = true
  const chat = await existing()
  const release = hold('chats/4/seen', 'POST')
  chat.seen('9')
  chat.closed()
  release()
  await tick()
  expect(chat.state.unread).toBe(false)
  expect(at('unread')).toHaveLength(2)
})

it('returns to the list and removes an inaccessible stored chat', async () => {
  messages.push(answer('9'))
  const chat = await existing()
  const release = hold('chats/4?from=9')
  event()
  await tick()
  release(new Response(null, { status: 404 }))
  await tick()
  expect(chat.state.open).toBeUndefined()
  expect(chat.state.composing).toBe(false)
  expect(chat.state.messages).toEqual([])
  expect(sessionStorage.length).toBe(0)
})

it('keeps a failed first send available to compose when the next one succeeds elsewhere', async () => {
  const chat = tab()
  chat.opened()
  const release = hold('chats', 'POST')
  chat.send({ text: 'Lost' })
  chat.send({ text: 'Sent' })
  await tick()
  chat.show()
  release(new Response(null, { status: 500 }))
  await tick()
  expect(messages.map(m => m.text)).toEqual(['Sent'])
  chat.compose()
  expect(chat.state.messages).toMatchObject([{ text: 'Lost', status: 'failed' }])
})

it('keeps a queued failure if the chat is reopened before the queue advances', async () => {
  messages.push(answer('9'))
  const chat = await existing()
  const release = hold('chats/4/messages', 'POST')
  chat.send({ text: 'First' })
  chat.send({ text: 'Second' })
  await tick()
  chat.show()
  chat.show('4')
  await tick()
  failures.push(new Response(null, { status: 500 }))
  release(new Response(null, { status: 500 }))
  await tick()
  expect(chat.state.messages.filter(m => m.status).map(m => m.text)).toEqual(['First', 'Second'])
})

it.each(['dispose', 'forget'] as const)('cancels queued work on %s', async action => {
  const chat = tab()
  chat.opened()
  const release = hold('chats', 'POST')
  chat.send({ text: 'One' })
  chat.send({ text: 'Two' })
  await tick()
  await chat[action]()
  release()
  await tick()
  expect(at('chats/4/messages')).toHaveLength(0)
  expect(chat.state.chats).toEqual([])
  expect(streams.size).toBe(0)
})

it('ignores a stale empty list after a background first send', async () => {
  const chat = tab('a.b.c')
  const list = hold('chats')
  chat.opened()
  await tick()
  const release = hold('chats', 'POST')
  chat.send({ text: 'First' })
  await tick()
  chat.show()
  streams.clear()
  release()
  await tick()
  list(Response.json({ chats: [], more: false, address: { ask: false } }))
  await tick()
  expect(chat.state.chats.map(c => c.id)).toEqual(['4'])
  expect(chat.state.composing).toBe(false)
})

it('stays on the list when a restored chat is gone and an empty list arrives late', async () => {
  localStorage.setItem(key, 'gwv_old')
  sessionStorage.setItem('greetwell.chat:' + baseUrl, JSON.stringify({ open: true, id: '4' }))
  const list = hold('chats')
  const page = hold('chats/4')
  const chat = tab()
  page(new Response(null, { status: 404 }))
  await tick()
  list()
  await tick()
  expect(chat.state.open).toBeUndefined()
  expect(chat.state.composing).toBe(false)
  expect(sessionStorage.length).toBe(0)
})

it('refreshes a signed-in unread dot even if the initial list was still loading at close', async () => {
  messages.push(answer('9'))
  unread = true
  const chat = tab('a.b.c')
  const list = hold('chats')
  chat.opened()
  chat.show('4')
  await tick()
  const seen = hold('chats/4/seen', 'POST')
  chat.seen('9')
  chat.closed()
  list()
  seen()
  await tick()
  expect(at('unread')).toHaveLength(2)
})

it('keeps the address error across a successful page and list refresh', async () => {
  messages.push(answer('9'))
  const chat = await existing()
  const release = hold('visitor/email', 'POST')
  const saving = chat.setAddress('sky@example.org')
  release(new Response(null, { status: 429, headers: { 'Retry-After': '30' } }))
  await saving
  event()
  await tick()
  expect(chat.state.problem?.code).toBe('limited')
})

it('returns two refused sends only in their own field, once and in order', async () => {
  localStorage.setItem(key, 'gwv_old')
  const chat = tab()
  chat.opened()
  chat.show('4')
  for (const name of ['a', 'b']) {
    failures.push(Response.json({ error: { message: 'program', fields: { files: '1' } } }, { status: 400 }))
    chat.send({ text: name, files: [new File(['ok'], name), new File(['#!'], name)] })
  }
  chat.compose()
  await tick()
  expect(chat.returned()).toBeUndefined()
  chat.show('4')
  await tick()
  expect(chat.state.messages).toHaveLength(0)
  const draft = chat.returned()!
  expect(draft.text).toBe('a\nb')
  expect(draft.rejected).toEqual(['a', 'b'])
  expect(await Promise.all(draft.files.map(f => f.text()))).toEqual(['ok', 'ok'])
  expect(chat.returned()).toBeUndefined()
})
