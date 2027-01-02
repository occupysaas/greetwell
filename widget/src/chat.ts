import type { components } from '../../web/src/api/schema'
import { sessionKey, type Identity } from './identity'
import { sanitizeBaseUrl } from './settings'
import { createStream } from './stream'

type Schema = components['schemas']
type Message = Schema['WidgetMessage']
type Draft = { text?: string, files?: File[], choice?: string, email?: string }
type Pending = Draft & { sentId: string, status: 'sending' | 'failed', files: File[], id?: never }
type List = { chats: Schema['WidgetChat'][], more: boolean, address: Schema['WidgetAddress'] }
type Problem = { code: string, retryAt?: number, fields?: Record<string, string> }
type Returned = { text: string, files: File[], rejected: string[], email?: string }

export function canMarkSeen(message: Message) {
  return message.from === 'team' && (message.kind === 'text' || message.kind === 'state')
}

export interface ChatState extends List {
  away?: Schema['WidgetAway']
  current?: Schema['WidgetChat']
  open?: string
  opened: boolean
  composing: boolean
  messages: ((Message & { status?: never }) | Pending)[]
  older: boolean
  newer: boolean
  firstUnread?: string
  unread: boolean
  typing: string
  problem?: Problem
}

interface Options {
  identity: Identity
  baseUrl: string
  onChange(): void
}

function post(data: unknown): RequestInit {
  return { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) }
}

async function upload(file: File): Promise<Schema['WidgetUpload']> {
  const bytes = new Uint8Array(await file.arrayBuffer())
  let binary = ''
  for (let i = 0; i < bytes.length; i += 8192) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 8192))
  }
  return { name: file.name, type: file.type, data: btoa(binary) }
}

function limited(response: Response) {
  const seconds = Number(response.headers.get('Retry-After'))
  return { code: seconds > 3600 ? 'daily' : 'limited', retryAt: Date.now() + seconds * 1000 }
}

async function checked(response: Response) {
  if (response.ok) return response
  if (response.status === 429) throw limited(response)
  const error = (await response.json().catch(() => null))?.error
  throw { code: error?.message || 'failed', fields: error?.fields, status: response.status }
}

export type Chat = ReturnType<typeof createChat>

export function createChat({ identity, baseUrl, onChange }: Options) {
  const origin = sanitizeBaseUrl(baseUrl)
  const key = sessionKey(origin)
  const initial = (): ChatState => ({
    chats: [], more: false, address: { ask: !identity.available }, opened: false, composing: false,
    messages: [], older: false, newer: false, unread: false, typing: '',
    current: undefined, open: undefined, away: undefined, firstUnread: undefined, problem: undefined,
  })
  const state = initial()
  let disposed = false
  let checkedUser = false
  let hasChats = false
  let minute: ReturnType<typeof setInterval>
  let expiry: ReturnType<typeof setTimeout>
  let lastTyping: number | undefined
  // A draft acquires an id on its first successful send, even after navigation.
  type Target = { id?: string }
  let target: Target = {}
  let session = 0
  const unsent = new Map<Pending, Target>()
  const returns = new Map<string | undefined, Returned>()
  const seenThrough = new Map<string, string>()
  let view = 0
  let listing = 0
  let reading = 0
  let checking = 0

  function change() {
    if (!disposed) onChange()
  }

  function save() {
    try {
      if (state.opened && state.open) sessionStorage.setItem(key, JSON.stringify({ open: true, id: state.open }))
      else sessionStorage.removeItem(key)
    } catch { /* Storage denied. */ }
  }

  type Load = 'page' | 'list' | 'away'
  let failedLoad: Load | undefined

  function recovered(load: Load) {
    if (failedLoad === load) state.problem = undefined
  }

  function problem(error: unknown, load?: Load) {
    failedLoad = load
    if (error instanceof Response && error.status === 429) state.problem = limited(error)
    else state.problem = (error as Problem)?.code ? error as Problem : { code: 'failed' }
    if (state.problem.code === 'visitor_unknown' || state.problem.code === 'blocked') stream.stop()
    change()
  }

  async function request(path: string, init?: RequestInit) {
    return checked(await identity.request('/widget/' + path, init))
  }

  function expired() {
    // Reopening without a secret must not dismiss a block or switch identities.
    if (state.problem?.code === 'blocked' || state.problem?.code === 'visitor_unknown') return
    if (state.open) return problem({ code: 'visitor_unknown' })
    listing++
    checking++
    stream.stop()
    hasChats = state.more = state.unread = false
    state.chats = []
    state.address = { ask: !identity.signedIn }
    state.problem = undefined
    state.composing = true
    change()
  }

  async function checkUnread() {
    if (!identity.available) {
      if (hasChats || state.unread || state.open) expired()
      return
    }
    if (identity.signedIn && checkedUser && !hasChats) return
    const check = ++checking
    checkedUser = true
    try {
      const answer = await (await request('unread')).json()
      if (check !== checking) return
      hasChats = answer.chats
      state.unread = answer.unread
      change()
    } catch (error) {
      if (check === checking && (error as Problem).code === 'visitor_unknown') expired()
    }
  }

  async function list(append = false) {
    const check = ++listing
    const before = append && state.chats.at(-1)?.id
    try {
      const data: List = await (await request('chats' + (before ? '?before=' + before : ''))).json()
      if (check !== listing) return
      recovered('list')
      state.chats = append ? state.chats.concat(data.chats) : data.chats
      state.more = data.more
      state.address = data.address
      hasChats = !!state.chats.length
      state.unread = state.chats.some(chat => chat.unread)
      if (state.more && !state.unread) void checkUnread()
      // Only auto-compose on first opening. Navigation takes precedence over a late list.
      if (!hasChats && !state.open && view === 0) state.composing = true
      change()
    } catch (error) {
      if (check !== listing) return
      if ((error as Problem).code === 'visitor_unknown' || !identity.available) expired()
      else problem(error, 'list')
    }
  }

  function delivered(): Message[] {
    return state.messages.filter((m): m is Message => !m.status)
  }

  function replace(messages: Message[]) {
    const ids = new Set(messages.map(m => m.sentId))
    for (const message of unsent.keys()) {
      if (ids.has(message.sentId)) unsent.delete(message)
    }
    const pending = state.messages.filter(m => m.status && !ids.has(m.sentId))
    state.messages = [...messages, ...pending]
  }

  type Mode = 'before' | 'after' | 'from'
  let waiting: Mode[] = []
  let loading: Promise<void> | undefined

  function cancelPages() {
    reading++
    waiting = []
    loading = undefined
  }

  function page(mode: Mode = 'from') {
    if (!state.open) return
    if (mode !== 'from' || !waiting.includes(mode)) waiting.push(mode)
    loading ??= drain(reading)
    return loading
  }

  async function drain(check: number) {
    while (check === reading && waiting.length) {
      const mode = waiting.shift()!
      if ((mode === 'before' && !state.older) || (mode === 'after' && !state.newer)) continue
      await loadPage(mode, check)
    }
    if (check === reading) loading = undefined
  }

  async function loadPage(mode: Mode, check: number) {
    const id = state.open
    if (!id) return
    const current = delivered()
    const cursor = (mode === 'after' ? current.at(-1) : current[0])?.id
    const path = 'chats/' + id
    try {
      let data: Schema['WidgetPage'] = await (await request(path + (cursor ? '?' + mode + '=' + cursor : ''))).json()
      if (check !== reading) return
      const messages = data.messages
      const older = data.older
      // A refresh can span more than the server's 200-message window.
      while (mode === 'from' && cursor && data.newer && data.messages.length) {
        data = await (await request(path + '?after=' + messages.at(-1)!.id)).json()
        if (check !== reading) return
        messages.push(...data.messages)
      }
      recovered('page')
      if (mode !== 'after') state.older = older
      if (mode !== 'before') state.newer = data.newer
      state.current = data.chat
      state.firstUnread = data.firstUnread
      state.away = data.away
      const loaded = mode === 'before' ? messages.concat(current) : mode === 'after' ? current.concat(messages) : messages
      // A POST can finish while this older snapshot is in flight.
      const known = new Set([...current, ...loaded].map(m => m.id))
      replace(loaded.concat(delivered().filter(m => !known.has(m.id))))
      change()
    } catch (error) {
      if (check !== reading) return
      if ((error as { status?: number })?.status === 404) {
        show()
        state.chats = state.chats.filter(chat => chat.id !== id)
        change()
      } else problem(error, 'page')
    }
  }

  async function availability() {
    const current = view
    try {
      const response = await checked(await fetch(origin + '/widget/away', { credentials: 'omit', redirect: 'error' }))
      const away = await response.json()
      if (current === view && !state.open) {
        recovered('away')
        state.away = away
        change()
      }
    } catch (error) {
      if (current === view && !state.open) problem(error, 'away')
    }
  }

  function refresh() {
    if (!state.opened || document.hidden || !identity.available) return
    void list()
    void page()
  }

  function teammate(name: string) {
    clearTimeout(expiry)
    state.typing = name
    if (name) expiry = setTimeout(() => teammate(''), 30000)
    change()
  }

  const stream = createStream({
    request: (path, init) => identity.request(path, init),
    onEvent(event) {
      if (event.kind === 'changed') refresh()
      else if (event.chat === state.open) teammate(event.typing ? event.name : '')
    },
    onState(status) {
      if (status === 'stopped' && state.typing) teammate('')
    },
  })

  function visibility() {
    clearInterval(minute)
    if (document.hidden || disposed) return
    if (state.opened) {
      if (!state.open) void availability()
      refresh()
      if (identity.available) stream.start()
      else expired()
    } else {
      void checkUnread()
      minute = setInterval(checkUnread, 60000)
    }
  }

  function typing(value: boolean) {
    if (!state.open || (value && (!state.opened || document.hidden))) return
    if (value ? lastTyping !== undefined && Date.now() - lastTyping < 5000 : lastTyping === undefined) return
    lastTyping = value ? Date.now() : undefined
    void request('chats/' + state.open + '/typing', post({ typing: value })).catch(() => {})
  }

  function show(id?: string) {
    typing(false)
    view++
    cancelPages()
    target = { id }
    state.current = undefined
    state.away = undefined
    state.open = id
    state.composing = false
    state.messages = id ? [...unsent.keys()].filter(m => unsent.get(m)?.id === id) : []
    state.firstUnread = undefined
    state.problem = undefined
    state.older = state.newer = false
    save()
    teammate('')
    if (id) void page()
    else void availability()
  }

  async function setAddress(email: string) {
    const current = view
    try {
      await request('visitor/email', post({ email }))
      if (current !== view) return
      state.address = { ask: true, typed: email }
      state.problem = undefined
      change()
    } catch (error) {
      if (current === view) problem(error)
    }
  }

  const attempted = new WeakSet<Pending>()
  let queue = Promise.resolve()
  function submit(message: Pending, first: boolean) {
    message.status = 'sending'
    state.problem = undefined
    typing(false)
    const current = session
    const destination = target
    unsent.set(message, destination)
    change()
    // A second quick send needs the chat id returned by the first.
    queue = queue.then(async () => {
      if (current !== session) return
      const { text, files, sentId, choice } = message
      const id = destination.id
      try {
        if (Array.from(text ?? '').length > 10000 || files.length > 10 || files.some(f => f.size > (10 << 20))
          || files.reduce((total, f) => total + f.size, 0) > (25 << 20)) throw { code: 'too_large' }
        const body = post({ sentId, text, choice, files: files.length ? await Promise.all(files.map(upload)) : undefined })
        if (current !== session) return
        if ((id || attempted.has(message)) && !identity.available) throw { code: 'visitor_unknown' }
        const send = async () => {
          if (!id) await identity.begin()
          if (current !== session) return
          attempted.add(message)
          const response = await request(id ? 'chats/' + id + '/messages' : 'chats', body)
          return await response.json() as Schema['WidgetSent']
        }
        let result
        try {
          result = await send()
        } catch (error) {
          if (current !== session || id || !first || identity.signedIn || (error as Problem).code !== 'visitor_unknown') throw error
          result = await send()
        }
        if (current !== session || !result) return
        unsent.delete(message)
        destination.id = result.chat.id
        if (!id) {
          listing++
          checking++
        }
        hasChats = true
        // The first message creates the lead, even if the visitor already went back.
        if (message.email && state.address.ask && !identity.signedIn) void setAddress(message.email)
        state.chats = [result.chat, ...state.chats.filter(c => c.id !== result.chat.id)]
        if (destination === target || state.open === result.chat.id) {
          state.current = result.chat
          state.open = result.chat.id
          state.composing = false
          const messages = delivered()
          if (!messages.some(m => m.id === result.message.id)) messages.push(result.message)
          replace(messages)
          save()
        }
        if (!id && state.opened) {
          // The old stream may have been opened before this contact existed.
          stream.stop()
          stream.start()
        }
        change()
      } catch (error) {
        if (current !== session) return
        const failure = error as Problem
        if (failure?.code === 'program' && failure.fields?.files) {
          unsent.delete(message)
          state.messages = state.messages.filter(m => m !== message)
          // Replies can arrive after navigation, including before a chat has an id.
          const draft = returns.get(id) ?? { text: '', files: [], rejected: [] }
          const positions = failure.fields.files.split(',').map(Number)
          if (message.email) draft.email = message.email
          draft.text = [draft.text, text].filter(Boolean).join('\n')
          files.forEach((file, i) => {
            if (positions.includes(i)) draft.rejected.push(file.name)
            else draft.files.push(file)
          })
          returns.set(id, draft)
          return change()
        }
        message.status = 'failed'
        if (failure?.code === 'too_large') unsent.delete(message)
        else if (!id && destination !== target) {
          // A later queued send may start a chat of its own.
          unsent.set(message, {})
        }
        if (failure?.code === 'blocked' || state.messages.includes(message)) problem(error)
        else change()
      }
    })
  }

  function reset() {
    session++
    target = {}
    view++
    cancelPages()
    listing++
    checking++
    clearInterval(minute)
    clearTimeout(expiry)
    stream.stop()
    seenThrough.clear()
    unsent.clear()
    returns.clear()
    lastTyping = undefined
    queue = Promise.resolve()
  }

  document.addEventListener('visibilitychange', visibility)
  try {
    const saved = JSON.parse(sessionStorage.getItem(key) ?? 'null')
    if (identity.available && saved?.open === true && typeof saved.id === 'string' && /^\d+$/.test(saved.id)) {
      target.id = state.open = saved.id
      state.opened = true
    }
  } catch { /* Storage denied or invalid. */ }
  visibility()

  return {
    state,
    opened() {
      if (state.opened) return
      state.opened = true
      checking++
      save()
      visibility()
      change()
    },
    closed() {
      typing(false)
      state.opened = false
      cancelPages()
      listing++
      stream.stop()
      save()
      clearInterval(minute)
      if (!document.hidden) minute = setInterval(checkUnread, 60000)
      change()
    },
    returned() {
      if (!state.opened || !(state.open || state.composing)) return
      const draft = returns.get(state.open)
      returns.delete(state.open)
      return draft
    },
    failed(id?: string) {
      return returns.has(id) || [...unsent].some(([message, destination]) => destination.id === id && message.status === 'failed')
    },
    show,
    compose() {
      show()
      state.composing = true
      for (const [message, destination] of unsent) {
        if (!destination.id && message.status === 'failed') state.messages.push(message)
      }
      change()
    },
    older() {
      if (!state.open && state.more) return list(true)
      if (state.older) return page('before')
    },
    newer() {
      if (state.newer) return page('after')
    },
    send(draft: Draft) {
      const sentId = Array.from(crypto.getRandomValues(new Uint8Array(16)), b => b.toString(16).padStart(2, '0')).join('')
      const message: Pending = { ...draft, files: draft.files?.slice() ?? [], sentId, status: 'sending' }
      state.messages.push(message)
      submit(message, true)
    },
    retry(sentId: string) {
      const message = state.messages.find(m => m.sentId === sentId)
      if (message?.status === 'failed') submit(message, false)
    },
    seen(id: string) {
      const chat = state.open
      if (!chat || !state.opened || document.hidden) return
      const previous = seenThrough.get(chat)
      if (previous && BigInt(previous) >= BigInt(id)) return
      seenThrough.set(chat, id)
      const current = session
      void request('chats/' + chat + '/seen', post({ message: id })).then(() => {
        if (current !== session) return
        hasChats = true
        if (!state.opened && !document.hidden) void checkUnread()
        // A newer answer or state may have arrived during this request.
        else if (state.open === chat && !state.newer && !delivered().some(m =>
          canMarkSeen(m) && BigInt(m.id) > BigInt(id))) {
          const item = state.chats.find(c => c.id === chat)
          if (item) item.unread = false
          state.unread = state.chats.some(c => c.unread)
          if (state.more && !state.unread) void checkUnread()
          change()
        }
      }).catch(() => {
        if (current !== session) return
        if (seenThrough.get(chat) === id) seenThrough.delete(chat)
      })
    },
    typing,
    setAddress,
    async file(id: string) {
      return (await request('files/' + id)).blob()
    },
    async forget() {
      if (identity.signedIn || disposed) return false
      reset()
      const deletion = identity.forget()
      checkedUser = hasChats = false
      Object.assign(state, initial(), { opened: state.opened, composing: true })
      visibility()
      change()
      return deletion
    },
    dispose() {
      disposed = true
      document.removeEventListener('visibilitychange', visibility)
      reset()
    },
  }
}
