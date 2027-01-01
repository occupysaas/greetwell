import { sanitizeBaseUrl, type ResolvedWidgetSettings } from './settings'

export interface Identity {
  readonly signedIn: boolean
  readonly available: boolean
  readonly state: 'none' | 'anonymous' | 'user' | 'unknown'
  request(path: string, init?: RequestInit): Promise<Response>
  begin(): Promise<void>
  forget(): Promise<boolean>
  check(): Promise<void>
  dispose(): void
}

interface Token {
  value: Promise<string>
  renewal?: Token
}

export const sessionKey = (origin: string) => 'greetwell.chat:' + origin

const visitor = '/widget/visitor'
// When storage is denied, keep the visitor across widget restarts on this page.
const memory = new Map<string, string | null>()

type Settings = Pick<ResolvedWidgetSettings, 'baseUrl' | 'userJwt'>

export function createIdentity(settings: Settings, changed?: () => void): Identity {
  // Retire outstanding work with the old session. The widget keeps this handle for shutdown.
  let session = createSession(settings, changed)
  return {
    get signedIn() { return session.signedIn },
    get available() { return session.available },
    get state() { return session.state },
    request: (path, init) => session.request(path, init),
    begin: () => session.begin(),
    check: () => session.check(),
    dispose: () => session.dispose(),
    forget() {
      const deletion = session.forget()
      if (!session.signedIn) session = createSession(settings, changed)
      return deletion
    },
  }
}

function createSession(
  { baseUrl, userJwt }: Settings,
  changed?: () => void,
): Identity {
  const origin = sanitizeBaseUrl(baseUrl)
  const key = 'greetwell.visitor:' + origin
  const signedIn = userJwt !== undefined
  let state: Identity['state'] = 'none'
  let disposed = false
  let token: Token | undefined
  let starting: Promise<void> | undefined
  let checked = false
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
      const value = memory.has(key) ? memory.get(key) : localStorage.getItem(key)
      return value && /^gwv_[\w-]+$/.test(value) ? value : null
    } catch {
      return memory.get(key) ?? null
    }
  }

  function store(value: string | null) {
    active()
    const inMemory = memory.has(key)
    memory.delete(key)
    try {
      if (value) localStorage.setItem(key, value)
      else localStorage.removeItem(key)
    } catch {
      if (value || !inMemory) memory.set(key, value)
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
      const value = typeof raw === 'string' ? raw.trim() : ''
      if (value.length > 8192 || !/^[\w-]+\.[\w-]+\.[\w-]+$/.test(value)) {
        reason = 'token_invalid'
        throw new Error()
      }
      return value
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
    if (!origin || typeof path !== 'string' || !/^\/(?![\/\\])/.test(path)) throw new Error('Expected a widget path')
    const headers = new Headers(init.headers)
    if (bearer) headers.set('Authorization', 'Bearer ' + bearer)
    else headers.delete('Authorization')
    try {
      return await fetch(origin + path, { ...init, headers, credentials: 'omit', redirect: 'error' })
    } catch {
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
      active()
      const response = await send(path, init, bearer)
      active()
      if (response.ok) {
        set(signedIn ? 'user' : 'anonymous')
        return response
      }
      if (response.status !== 401) return response
      const code = (await response.clone().json().catch(() => null))?.error?.message
      active()
      if (!signedIn && code === 'visitor_unknown') {
        if (read() === bearer) store(null)
        set('none')
        return response
      }
      if (!signedIn) return response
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
      if (response.status === 429) throw response
      if (!response.ok) throw new Error('Sign-in failed')
      if (stored && stored === read()) store(null)
    } else {
      if (!stored) {
        const response = await send(visitor, { method: 'POST' }, null)
        active()
        if (response.status === 429) throw response
        if (response.status === 403 && (await response.json().catch(() => null))?.error?.message === 'blocked') {
          throw { code: 'blocked' }
        }
        const secret = response.status === 201 && (await response.json().catch(() => null))?.secret
        if (typeof secret !== 'string' || !/^gwv_[\w-]+$/.test(secret)) {
          throw new Error('Could not create visitor')
        }
        if (!read()) store(secret)
      }
      set('anonymous')
    }
  }

  async function start() {
    if (!navigator.locks) return create()
    let started = false
    try {
      await navigator.locks.request(key, () => {
        started = true
        return create()
      })
    } catch (error) {
      if (started || !(error instanceof DOMException && error.name === 'SecurityError')) throw error
      await create()
    }
  }

  function dispose() {
    disposed = true
    token = undefined
    state = 'none'
  }

  return {
    signedIn,
    get available() { return signedIn || !!read() },
    get state() { return state },
    request,
    async check() {
      if (disposed || (checked && state !== 'unknown') || (!signedIn && !read())) return
      checking ??= request(visitor).then(async response => {
        if (!response.ok) return
        const answer = await response.json().catch(() => null)
        if (!disposed && answer?.kind !== (signedIn ? 'user' : 'anonymous')) {
          unknown('Unexpected visitor response')
        } else checked = true
      }, () => {}).finally(() => { checking = undefined })
      return checking
    },
    begin() {
      starting ??= start().finally(() => { starting = undefined })
      return starting
    },
    dispose,
    async forget() {
      if (disposed) return false
      try { sessionStorage.removeItem(sessionKey(origin)) } catch { /* Storage denied. */ }
      const stored = read()
      if (stored) store(null)
      dispose()
      if (!stored) return true
      // Only these deletion requests may still use the discarded secret.
      for (let attempt = 0; attempt < 2; attempt++) {
        const response = await send(visitor, { method: 'DELETE', keepalive: true }, stored).catch(() => null)
        if (response?.ok) return true
      }
      return false
    },
  }
}
