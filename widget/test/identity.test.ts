// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createIdentity } from '../src/identity'
import { MESSAGES } from '../src/i18n'
import { resolveSettings } from '../src/settings'
import { bootFromBrowser } from '../src/widget'

const baseUrl = 'https://support.example.com'
const token = 'one.two.three'
const other = 'four.five.six'
const secret = 'gwv_visitor'
const w = window as Window & {
  greetwellSettings?: Record<string, unknown>
  Greetwell?: (cmd: string, arg?: unknown) => void
}
const send = vi.fn<typeof fetch>()
const user = () => Response.json({ kind: 'user', contact: false })
const denied = (message: string, status = 401) => Response.json({ error: { message } }, { status })

beforeEach(() => {
  vi.stubGlobal('fetch', send.mockReset())
  vi.spyOn(console, 'warn').mockImplementation(() => {})
})

afterEach(async () => {
  send.mockResolvedValue(new Response(null, { status: 204 }))
  w.Greetwell?.('shutdown')
  await Promise.resolve()
  delete w.Greetwell
  delete w.greetwellSettings
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  localStorage.clear()
})

it('takes only the token from identity settings and requires opt-in for compatibility', () => {
  const intercomSettings = { intercom_user_jwt: token }
  const plain = { email: 'a@example.com', user_id: 42, user_hash: 'hash' }
  expect(resolveSettings({ server: {}, intercomSettings, greetwellSettings: plain }).userJwt).toBeUndefined()
  const server = { intercom_compat: true }
  expect(resolveSettings({ server, intercomSettings }).userJwt).toBe(token)
  expect(resolveSettings({ server, intercomSettings, greetwellSettings: { userJwt: other } }).userJwt).toBe(other)
})

async function opening(url: RequestInfo | URL) {
  if (String(url).endsWith('/visitor')) return user()
  if (String(url).endsWith('/live')) return new Response(new ReadableStream())
  if (String(url).endsWith('/chats')) return Response.json({ chats: [], address: { ask: false }, more: false })
  return Response.json({ chats: false, unread: false, away: false, email: false })
}

it('checks unread once per user and reuses that token until update and boot', async () => {
  vi.useFakeTimers()
  send.mockImplementation(opening)
  w.greetwellSettings = { baseUrl }
  await bootFromBrowser()
  w.Greetwell!('show')
  expect(send.mock.calls.map(([url]) => url)).toEqual([baseUrl + '/widget/away'])
  expect(localStorage.length).toBe(0)
  for (const [cmd, value] of [['update', token], ['boot', other]]) {
    send.mockClear()
    const userJwt = vi.fn(() => value)
    w.Greetwell!(cmd!, { userJwt })
    await vi.advanceTimersByTimeAsync(0)
    expect(send).toHaveBeenCalledOnce()
    expect(send.mock.calls[0]![0]).toBe(baseUrl + '/widget/unread')
    expect(auth(0)).toBe('Bearer ' + value)
    w.Greetwell!('show')
    w.Greetwell!('hide')
    w.Greetwell!('show')
    await vi.advanceTimersByTimeAsync(0)
    expect(userJwt).toHaveBeenCalledOnce()
    const checks = send.mock.calls.filter(([url]) => url === baseUrl + '/widget/visitor')
    expect(checks).toHaveLength(1)
    expect(checks[0]![1]?.method ?? 'GET').toBe('GET')
    expect(new Headers(checks[0]![1]?.headers).get('Authorization')).toBe('Bearer ' + value)
  }
  expect(localStorage.length).toBe(0)
})

const path = '/widget/visitor'
const created = () => Response.json({ secret }, { status: 201 })
const auth = (i: number) => new Headers(send.mock.calls[i]![1]?.headers).get('Authorization')

async function visitor() {
  send.mockResolvedValueOnce(created())
  const id = createIdentity({ baseUrl })
  await id.begin()
  expect(id.state).toBe('anonymous')
  return id
}

it('serializes first messages across tabs and reads storage inside the lock', async () => {
  let queue = Promise.resolve()
  const request = vi.fn((_: string, run: () => Promise<void>) => queue = queue.then(run))
  vi.stubGlobal('navigator', { locks: { request } })
  send.mockResolvedValueOnce(created())
  const a = createIdentity({ baseUrl })
  const b = createIdentity({ baseUrl })
  await Promise.all([a.begin(), a.begin(), b.begin()])
  expect(request).toHaveBeenCalled()
  expect(send).toHaveBeenCalledOnce()
  expect(auth(0)).toBeNull()
  expect(b.state).toBe('anonymous')
  expect(localStorage.length).toBe(1)
})

it('reads again without locks, and forgets locally and on the server', async () => {
  vi.stubGlobal('navigator', {})
  const tab = createIdentity({ baseUrl })
  await visitor()
  await tab.begin()
  expect(send).toHaveBeenCalledOnce()
  send.mockResolvedValueOnce(new Response(null, { status: 204 }))
  await tab.forget()
  expect(auth(1)).toBe('Bearer ' + secret)
  expect(send.mock.calls[1]![1]?.method).toBe('DELETE')
  expect(localStorage.length).toBe(0)
  expect(tab.state).toBe('none')
})

it('uses memory when storage is denied', async () => {
  vi.stubGlobal('localStorage', undefined)
  const id = await visitor()
  await id.begin()
  send.mockResolvedValueOnce(Response.json({ kind: 'anonymous' }))
  await id.request(path)
  expect(auth(1)).toBe('Bearer ' + secret)
  send.mockResolvedValueOnce(new Response(null, { status: 204 }))
  await id.forget()
})

it('sends the secret on sign-in and clears it only after success', async () => {
  await visitor()
  const id = createIdentity({ baseUrl, userJwt: token })
  send.mockResolvedValueOnce(denied('token_invalid')).mockResolvedValueOnce(user())
  await expect(id.begin()).rejects.toThrow()
  expect(id.state).toBe('unknown')
  expect(localStorage.length).toBe(1)
  await id.begin()
  expect(auth(2)).toBe('Bearer ' + token)
  expect(send.mock.calls[2]![1]?.body).toBe(JSON.stringify({ visitor: secret }))
  expect(id.state).toBe('user')
  expect(localStorage.length).toBe(0)
})

it('keeps the secret until a definite visitor_unknown', async () => {
  const id = await visitor()
  send.mockRejectedValueOnce(new Error(secret))
  await expect(id.request(path)).rejects.toThrow()
  for (const status of [500, 429, 403, 401]) {
    expect(localStorage.length).toBe(1)
    send.mockResolvedValueOnce(denied('visitor_unknown', status))
    expect((await id.request(path)).status).toBe(status)
  }
  expect(localStorage.length).toBe(0)
  expect(id.state).toBe('none')
  expect(JSON.stringify(vi.mocked(console.warn).mock.calls)).not.toContain(secret)
})

it('shares a renewal and retries each request only once', async () => {
  const jwt = vi.fn().mockReturnValueOnce(token).mockReturnValue(other)
  const id = createIdentity({ baseUrl, userJwt: jwt })
  send.mockImplementation(async () => denied('token_expired'))
  await Promise.all([id.request(path), id.request(path)])
  expect(jwt).toHaveBeenCalledTimes(2)
  expect([0, 1, 2, 3].map(auth)).toEqual([token, token, other, other].map(t => 'Bearer ' + t))
  expect(send).toHaveBeenCalledTimes(4)
  expect(id.state).toBe('unknown')
})

it.each(['throws', 'timeout', 'html'])('tries again after a provider failure (%s)', async failure => {
  vi.useFakeTimers()
  const jwt = vi.fn().mockImplementationOnce(() => {
    if (failure === 'throws') throw new Error(token)
    if (failure === 'timeout') return new Promise(() => {})
    return '<html>' + token
  }).mockReturnValue(token)
  const id = createIdentity({ baseUrl, userJwt: jwt })
  const failed = expect(id.begin()).rejects.toThrow()
  await vi.advanceTimersByTimeAsync(10000)
  await failed
  expect(id.state).toBe('unknown')
  expect(send).not.toHaveBeenCalled()
  expect(console.warn).toHaveBeenCalled()
  expect(JSON.stringify(vi.mocked(console.warn).mock.calls)).not.toContain(token)
  send.mockResolvedValueOnce(user())
  await id.begin()
  expect(id.state).toBe('user')
})

it('accepts only paths, omits cookies and refuses redirects', async () => {
  const id = createIdentity({ baseUrl, userJwt: token })
  for (const url of ['https://elsewhere.example', '//elsewhere.example', '/\\elsewhere.example']) {
    await expect(id.request(url)).rejects.toThrow()
  }
  expect(send).not.toHaveBeenCalled()
  send.mockResolvedValueOnce(user())
  await id.request(path, { credentials: 'include', redirect: 'follow' })
  expect(send.mock.calls[0]![1]).toMatchObject({ credentials: 'omit', redirect: 'error' })
})

it('discards a late creation after shutdown', async () => {
  const reply = Promise.withResolvers<Response>()
  send.mockReturnValueOnce(reply.promise)
  const id = createIdentity({ baseUrl })
  const pending = id.begin().catch(() => {})
  await vi.waitFor(() => expect(send).toHaveBeenCalledOnce())
  await id.forget()
  reply.resolve(created())
  await pending
  expect(id.state).toBe('none')
  expect(localStorage.length).toBe(0)
})

it.each(['boot', 'update', 'shutdown'])('ignores late visitor_unknown after %s', async cmd => {
  await visitor()
  w.greetwellSettings = { baseUrl }
  const reply = Promise.withResolvers<Response>()
  send.mockReturnValueOnce(reply.promise).mockImplementation(opening)
  await bootFromBrowser()
  expect(send).toHaveBeenCalledTimes(2)
  expect(auth(1)).toBe('Bearer ' + secret)
  const key = localStorage.key(0)!
  send.mockResolvedValueOnce(new Response(null, { status: 204 }))
  w.Greetwell!(cmd, { userJwt: token })
  if (cmd === 'shutdown') {
    expect(localStorage.length).toBe(0)
    localStorage.setItem(key, secret)
  }
  reply.resolve(denied('visitor_unknown'))
  await new Promise(resolve => setTimeout(resolve, 0))
  expect(localStorage.getItem(key)).toBe(secret)
})

it('shows the failure and retries on reopening', async () => {
  const userJwt = vi.fn(() => '')
  send.mockImplementation(opening)
  w.greetwellSettings = { baseUrl, userJwt }
  await bootFromBrowser()
  w.Greetwell!('show')
  const card = document.querySelector('#greetwell-widget-root')!.shadowRoot!.querySelector('.gw-card')!
  await vi.waitFor(() => expect(card.textContent).toContain(MESSAGES.en.unknown))
  w.Greetwell!('hide')
  userJwt.mockReturnValue(token)
  w.Greetwell!('show')
  await vi.waitFor(() => expect(card.textContent).not.toContain(MESSAGES.en.unknown))
  expect(send.mock.calls.map((_, i) => auth(i))).toContain('Bearer ' + token)
})

it('does not reuse the page token when shown again after shutdown', async () => {
  const userJwt = vi.fn(() => token)
  w.greetwellSettings = { baseUrl, userJwt }
  await bootFromBrowser()
  w.Greetwell!('shutdown')
  userJwt.mockClear()
  w.Greetwell!('show')
  await Promise.resolve()
  expect(userJwt).not.toHaveBeenCalled()
})

it('retains a memory-only visitor for sign-in on the same page', async () => {
  vi.stubGlobal('localStorage', undefined)
  const id = await visitor()
  id.dispose()
  send.mockResolvedValueOnce(user())
  await createIdentity({ baseUrl, userJwt: token }).begin()
  expect(send.mock.calls[1]![1]?.body).toBe(JSON.stringify({ visitor: secret }))
})

it('does not send the secret to a second support origin', async () => {
  await visitor()
  await createIdentity({ baseUrl: 'https://second.example.com' }).check()
  expect(send).toHaveBeenCalledOnce()
})

it('shares a renewal even when the second expiration arrives after the retry', async () => {
  const jwt = vi.fn().mockReturnValueOnce(token).mockReturnValue(other)
  const id = createIdentity({ baseUrl, userJwt: jwt })
  const late = Promise.withResolvers<Response>()
  send.mockResolvedValueOnce(denied('token_expired')).mockReturnValueOnce(late.promise)
    .mockResolvedValueOnce(user()).mockResolvedValueOnce(user())
  const a = id.request(path)
  const b = id.request(path)
  await a
  late.resolve(denied('token_expired'))
  await b
  expect(jwt).toHaveBeenCalledTimes(2)
  expect(auth(3)).toBe('Bearer ' + other)
})

it('shares a failed renewal too, then asks again at the next use', async () => {
  const jwt = vi.fn().mockReturnValueOnce(token).mockReturnValueOnce('').mockReturnValue(other)
  const id = createIdentity({ baseUrl, userJwt: jwt })
  const late = Promise.withResolvers<Response>()
  send.mockResolvedValueOnce(denied('token_expired')).mockReturnValueOnce(late.promise)
    .mockResolvedValueOnce(user())
  const a = id.request(path)
  const b = id.request(path)
  await expect(a).rejects.toThrow()
  late.resolve(denied('token_expired'))
  await expect(b).rejects.toThrow()
  expect(jwt).toHaveBeenCalledTimes(2)
  await id.request(path)
  expect(id.state).toBe('user')
})

it('rejects an unexpected answer to the opening check', async () => {
  const id = createIdentity({ baseUrl, userJwt: token })
  send.mockResolvedValueOnce(Response.json({ kind: 'anonymous' }))
  await id.check()
  expect(id.state).toBe('unknown')
})

it('handles shutdown queued while the configuration is loading', async () => {
  const config = Promise.withResolvers<Response>()
  send.mockReturnValueOnce(config.promise)
  const page = w as typeof w & { __greetwellScriptOrigin?: string }
  page.__greetwellScriptOrigin = baseUrl
  const q: [string, unknown][] = []
  page.Greetwell = Object.assign((cmd: string) => { q.push([cmd, undefined]) }, { q })
  try {
    const boot = bootFromBrowser()
    page.Greetwell('shutdown')
    config.resolve(Response.json({ enabled: true }))
    await boot
    expect(document.getElementById('greetwell-widget-root')).toBeNull()
  } finally {
    delete page.__greetwellScriptOrigin
  }
})

async function expectOpening(jwt?: string) {
  vi.useFakeTimers()
  send.mockClear().mockImplementation(opening)
  w.Greetwell!('show')
  await vi.advanceTimersByTimeAsync(0)
  const requests = send.mock.calls.filter(([url]) => !String(url).endsWith('/away'))
  if (!jwt) expect(requests).toHaveLength(0)
  else {
    expect(requests.some(([url]) => String(url).endsWith('/chats'))).toBe(true)
    for (const [, init] of requests) expect(new Headers(init?.headers).get('Authorization')).toBe('Bearer ' + jwt)
  }
  expect(console.warn).not.toHaveBeenCalled()
}

it.each(['boot', 'update'])('keeps the user given to %s until the page changes users', async cmd => {
  w.greetwellSettings = { baseUrl }
  await bootFromBrowser()
  w.Greetwell!(cmd, { userJwt: token })
  w.Greetwell!('update', { title: 'x' })
  await expectOpening(token)
  w.greetwellSettings.userJwt = other
  w.Greetwell!('update')
  await expectOpening(other)
  delete w.greetwellSettings.userJwt
  w.Greetwell!('update')
  await expectOpening()
})

it.each([null, undefined])('signs out on an explicit %s until boot restores the page settings', async userJwt => {
  w.greetwellSettings = { baseUrl, userJwt: other }
  await bootFromBrowser()
  w.Greetwell!('boot', { userJwt: token })
  w.Greetwell!('update', { userJwt })
  await expectOpening()
  w.Greetwell!('update', { title: 'x' })
  await expectOpening()
  w.Greetwell!('boot')
  await expectOpening(other)
})

it('forgets the supplied user on shutdown, including on later show and boot', async () => {
  w.greetwellSettings = { baseUrl }
  await bootFromBrowser()
  w.Greetwell!('boot', { userJwt: token })
  await expectOpening(token)
  w.Greetwell!('shutdown')
  await expectOpening()
  w.Greetwell!('boot')
  await expectOpening()
})

it.each([null, undefined])('respects a page sign-out (%s) even with compatibility on', async userJwt => {
  w.greetwellSettings = { baseUrl, userJwt, compat: 'intercom' }
  vi.stubGlobal('intercomSettings', { intercom_user_jwt: other })
  await bootFromBrowser()
  await expectOpening()
})

it.each([0, 403, 404, 429, 500, 503])('keeps identity and retries an initial failed check (%i)', async status => {
  const known = await visitor()
  const fail = () => status ? send.mockResolvedValueOnce(denied('blocked', status))
    : send.mockRejectedValueOnce(new Error('offline'))
  fail()
  if (status) expect((await known.request(path)).status).toBe(status)
  else await expect(known.request(path)).rejects.toThrow()
  expect(known.state).toBe('anonymous')
  const fresh = createIdentity({ baseUrl })
  fail()
  await fresh.check()
  expect(fresh.state).toBe('none')
  expect(localStorage.getItem(localStorage.key(0)!)).toBe(secret)
  send.mockResolvedValueOnce(Response.json({ kind: 'anonymous' }))
  await fresh.check()
  expect(fresh.state).toBe('anonymous')
  expect(console.warn).not.toHaveBeenCalled()
})

it('rejects failed visitor creation without changing identity', async () => {
  const id = createIdentity({ baseUrl })
  send.mockResolvedValueOnce(denied('limited', 429))
  await expect(id.begin()).rejects.toThrow()
  expect(id.state).toBe('none')
})

it('honours a page that adds userJwt with an explicit undefined after boot', async () => {
  w.greetwellSettings = { baseUrl }
  await bootFromBrowser()
  w.Greetwell!('boot', { userJwt: token })
  w.greetwellSettings.userJwt = undefined
  w.Greetwell!('update')
  await expectOpening()
})

it('ignores malformed page settings when restarting', async () => {
  await bootFromBrowser()
  Object.assign(w, { greetwellSettings: 'invalid' })
  w.Greetwell!('update')
  expect(document.querySelector('#greetwell-widget-root')).not.toBeNull()
})

it('creates a visitor when the browser denies the lock', async () => {
  const request = vi.fn().mockRejectedValue(new DOMException('', 'SecurityError'))
  vi.stubGlobal('navigator', { locks: { request } })
  await visitor()
  expect(send).toHaveBeenCalledOnce()
})

it('does not retry a failed creation inside the lock', async () => {
  const request = (_: string, run: () => Promise<void>) => run()
  vi.stubGlobal('navigator', { locks: { request } })
  const error = new DOMException('', 'SecurityError')
  const id = createIdentity({ baseUrl, userJwt: token }, () => { throw error })
  send.mockImplementation(async () => user())
  await expect(id.begin()).rejects.toBe(error)
  expect(send).toHaveBeenCalledOnce()
})

it('trims whitespace around a token from the endpoint', async () => {
  send.mockResolvedValueOnce(user())
  await createIdentity({ baseUrl, userJwt: async () => ' ' + token + '\n' }).request(path)
  expect(auth(0)).toBe('Bearer ' + token)
})

it('distinguishes a blocked visitor from other forbidden requests', async () => {
  const id = createIdentity({ baseUrl })
  send.mockResolvedValueOnce(denied('forbidden', 403)).mockResolvedValueOnce(denied('blocked', 403))
  await expect(id.begin()).rejects.toThrow()
  await expect(id.begin()).rejects.toMatchObject({ code: 'blocked' })
  expect(id.available).toBe(false)
})
