import { sanitizeBaseUrl, type ResolvedWidgetSettings } from './settings'

export interface Identity {
  readonly state: 'none' | 'anonymous' | 'user' | 'unknown'
  request(path: string, init?: RequestInit): Promise<Response>
  begin(): Promise<void>
  forget(): Promise<void>
  check(): Promise<void>
  dispose(): void
}

interface Token {
  value: Promise<string>
  renewal?: Token
}

const visitor = '/widget/visitor'
// When storage is denied, keep the visitor across widget restarts on this page.
const memory = new Map<string, string>()

export function createIdentity(
  { baseUrl, userJwt }: Pick<ResolvedWidgetSettings, 'baseUrl' | 'userJwt'>,
  changed?: () => void,
): Identity {
  const origin = sanitizeBaseUrl(baseUrl)
  const key = 'greetwell.visitor:' + origin
  const signedIn = userJwt !== undefined
  let state: Identity['state'] = 'none'
  let disposed = false
  let token: Token | undefined
  let starting: Promise<void> | undefined
  let checking: Promise<void> | undefined

  function active() {
    if (disposed) throw new Error('Widget identity replaced')
  }

  function set(next: Identity['state']) {
    active()
    state = next
    changed?.()
  }

  function unknown(reason: string) {
    set('unknown')
    console.warn('Greetwell:', reason)
  }

  function read() {
    try {
      const value = memory.get(key) ?? localStorage.getItem(key)
      return value && /^gwv_[\w-]+$/.test(value) ? value : null
    } catch {
      return memory.get(key) ?? null
    }
  }

  function store(value: string | null) {
    active()
    memory.delete(key)
    try {
      if (value) localStorage.setItem(key, value)
      else localStorage.removeItem(key)
    } catch {
      if (value) memory.set(key, value)
    }
  }

  async function loadToken(): Promise<string> {
    active()
    let timer: ReturnType<typeof setTimeout> | undefined
    let reason = 'userJwt failed'
    try {
      const timeout = new Promise<never>((_, reject) => {
        timer = setTimeout(() => {
          reason = 'userJwt timed out'
          reject()
        }, 10000)
      })
      const raw = await Promise.race([typeof userJwt === 'function' ? userJwt() : userJwt, timeout])
      if (typeof raw !== 'string' || raw.length > 8192 || !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(raw)) {
        reason = 'token_invalid'
        throw new Error()
      }
      return raw
    } catch {
      active()
      token = undefined
      unknown(reason)
      throw new Error(reason)
    } finally {
      clearTimeout(timer)
    }
  }

  async function send(path: string, init: RequestInit, bearer: string | null) {
    active()
    if (!origin || typeof path !== 'string' || !/^\/(?![\/\\])/.test(path)) throw new Error('Expected a widget path')
    const headers = new Headers(init.headers)
    if (bearer) headers.set('Authorization', 'Bearer ' + bearer)
    else headers.delete('Authorization')
    try {
      return await fetch(origin + path, { ...init, headers, credentials: 'omit', redirect: 'error' })
    } catch {
      unknown('Widget request failed')
      throw new Error('Widget request failed')
    }
  }

  async function request(path: string, init: RequestInit = {}): Promise<Response> {
    active()
    if (signedIn) token ??= { value: Promise.resolve().then(loadToken) }
    let used = token
    for (let attempt = 0; ; attempt++) {
      const bearer = used ? await used.value : read()
      if (!bearer) throw new Error('No widget identity')
      const response = await send(path, init, bearer)
      active()
      if (response.ok) {
        set(signedIn ? 'user' : 'anonymous')
        return response
      }
      if (response.status !== 401) {
        unknown('Widget request failed (' + response.status + ')')
        return response
      }
      const code = (await response.clone().json().catch(() => null))?.error?.message
      active()
      if (!signedIn && code === 'visitor_unknown') {
        if (read() === bearer) store(null)
        set('none')
        return response
      }
      if (used === token) token = undefined
      if (used && attempt === 0 && code === 'token_expired' && typeof userJwt === 'function') {
        // Even a late 401 shares the first renewal, including a failed one.
        if (!used.renewal) {
          token ??= { value: Promise.resolve().then(loadToken) }
          used.renewal = token
        }
        used = used.renewal
        continue
      }
      unknown(code === 'token_invalid' || code === 'token_expired' ? code : 'Unauthorized')
      return response
    }
  }

  async function create() {
    active()
    const stored = read()
    if (signedIn) {
      const response = await request(visitor, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(stored ? { visitor: stored } : {}),
      })
      active()
      if (!response.ok) throw new Error('Sign-in failed')
      if (stored && stored === read()) store(null)
    } else {
      if (!stored) {
        const response = await send(visitor, { method: 'POST' }, null)
        active()
        const secret = response.status === 201 && (await response.json().catch(() => null))?.secret
        if (typeof secret !== 'string' || !/^gwv_[\w-]+$/.test(secret)) {
          unknown('Could not create visitor')
          throw new Error('Could not create visitor')
        }
        if (!read()) store(secret)
      }
      set('anonymous')
    }
  }

  function dispose() {
    disposed = true
    token = undefined
    state = 'none'
  }

  return {
    get state() { return state },
    request,
    async check() {
      if (disposed || (state !== 'none' && state !== 'unknown') || (!signedIn && !read())) return
      checking ??= request(visitor).then(async response => {
        if (!response.ok) return
        const answer = await response.json().catch(() => null)
        if (!disposed && answer?.kind !== (signedIn ? 'user' : 'anonymous')) {
          unknown('Unexpected visitor response')
        }
      }, () => {}).finally(() => { checking = undefined })
      return checking
    },
    begin() {
      starting ??= (navigator.locks ? navigator.locks.request(key, create) : create())
        .finally(() => { starting = undefined })
      return starting
    },
    dispose,
    async forget() {
      if (disposed) return
      const stored = read()
      if (stored) store(null)
      const deletion = stored && send(visitor, { method: 'DELETE', keepalive: true }, stored)
      dispose()
      if (deletion) await deletion.catch(() => {})
    },
  }
}
