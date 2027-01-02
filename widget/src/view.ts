import { canMarkSeen, type Chat, type ChatState } from './chat'
import type { Identity } from './identity'
import { MESSAGES, type LocaleCode } from './i18n'
import { rich } from './rich'

type Message = ChatState['messages'][number]
type Delivered = Extract<Message, { id: string }>
type Ticket = NonNullable<ChatState['chats'][number]['ticket']>

function stateName(state: Delivered['state'], words: typeof MESSAGES.en) {
  if (!state) return ''
  if (state.name) return state.name
  switch (state.category) {
    case 'submitted': return words.ticketSubmitted
    case 'in_progress': return words.ticketInProgress
    case 'waiting_on_customer': return words.ticketWaiting
    case 'resolved': return words.ticketResolved
    default: return state.category
  }
}

function element<K extends keyof HTMLElementTagNameMap>(tag: K, className = '', text = '') {
  const node = document.createElement(tag)
  node.className = className
  node.textContent = text
  return node
}

function button(text: string, click: () => void, className = '') {
  const node = element('button', className, text)
  node.type = 'button'
  node.onclick = click
  return node
}

function label(node: HTMLElement, value: string) {
  node.setAttribute('aria-label', value)
}

function dot(text: string) {
  const mark = element('span', 'gw-dot')
  if (text) mark.append(element('span', 'gw-sr', text))
  return mark
}

function authored(text: string) {
  const node = element('bdi', '', text)
  node.dir = 'auto'
  return node
}

function fileSize(bytes: number, locale: string) {
  const unit = bytes >= 1024 ** 2 ? 2 : bytes >= 1024 ? 1 : 0
  const amount = (bytes / 1024 ** unit).toLocaleString(locale, { maximumFractionDigits: 1 })
  return amount + ' ' + ['B', 'KB', 'MB'][unit]
}

function attachment(file: Delivered['files'][number], chat: Chat, log: HTMLElement, locale: string,
  save: (name: string, blob: Blob) => void) {
  const box = element('span', 'gw-file')
  box.append(authored(file.name))
  const download = button('', async () => {
    if (download.disabled) return
    download.disabled = true
    try {
      const blob = await chat.file(file.id)
      if (box.isConnected) save(file.name, blob)
    } catch {
      // Leave the button available for another attempt.
    } finally {
      download.disabled = false
    }
  })
  download.append(authored(file.name), ' (', authored(fileSize(file.size, locale)), ')')
  let observer: IntersectionObserver | undefined
  let url = ''
  function release() {
    observer?.disconnect()
    if (url) URL.revokeObjectURL(url)
    url = ''
  }
  function fallback() {
    release()
    box.replaceChildren(download)
  }
  async function preview() {
    try {
      const blob = await chat.file(file.id)
      if (!box.isConnected) return
      const image = element('img')
      image.alt = file.name
      image.dir = 'auto'
      if (file.width && file.height) image.style.aspectRatio = file.width + '/' + file.height
      image.onerror = fallback
      image.src = url = URL.createObjectURL(new Blob([blob], { type: file.type }))
      box.replaceChildren(image)
    } catch {
      fallback()
    }
  }
  if (/^image\/(png|jpeg|gif|webp)$/.test(file.type) && typeof IntersectionObserver !== 'undefined') {
    observer = new IntersectionObserver(entries => {
      if (!entries.some(entry => entry.isIntersecting)) return
      observer?.disconnect()
      void preview()
    }, { root: log, rootMargin: '200px 0px' })
    observer.observe(box)
  } else fallback()
  return { box, release }
}

export function createView(body: HTMLElement, launcher: HTMLElement, chat: Chat, identity: Identity) {
  const state = chat.state
  const start = element('div', 'gw-start')
  const notice = element('div', 'gw-card')
  notice.setAttribute('role', 'status')
  const away = element('p', 'gw-away')
  const log = element('div', 'gw-log')
  log.setAttribute('role', 'log')
  log.tabIndex = 0
  const content = element('div')
  log.append(content)
  let endTop: number | undefined
  // Keep history navigable without announcing the whole page.
  log.setAttribute('aria-live', 'off')
  const arrivals = element('div', 'gw-sr')
  arrivals.setAttribute('aria-live', 'polite')
  let newest: bigint | undefined
  let history = true
  const options = element('div', 'gw-options')
  const heading = element('div', 'gw-ticket')
  const closed = element('p')
  const typing = element('div', 'gw-typing')
  const address = element('div', 'gw-address')
  const email = element('input')
  email.type = 'email'
  const emailLabel = element('label')
  const ok = button('OK', saveEmail)
  const files = element('div', 'gw-files')
  const writer = element('div', 'gw-writer')
  const field = element('textarea')
  field.rows = 2
  field.dir = 'auto'
  const picker = element('input')
  picker.type = 'file'
  picker.hidden = picker.multiple = true
  const attach = button('+', () => picker.click())
  const submit = button('➤', send, 'gw-send')
  writer.append(field, picker, attach, submit)
  let locale: LocaleCode = 'en'
  let format = 'en'
  let m = MESSAGES.en
  const downloads = new Map<string, ReturnType<typeof setTimeout>>()

  function save(name: string, blob: Blob) {
    const link = element('a')
    link.download = name
    // Never let a download execute as active content on the host page.
    const url = URL.createObjectURL(new Blob([blob], { type: 'application/octet-stream' }))
    link.href = url
    // Safari may read the blob after click returns.
    downloads.set(url, setTimeout(() => {
      URL.revokeObjectURL(url)
      downloads.delete(url)
    }, 60000))
    link.click()
  }

  let screen = ''
  let selected: File[] = []
  const drafts = new Map<string, { text: string, files: File[], email: string, editing: boolean }>()
  let draftEmail = ''
  let shownFiles: File[] | undefined
  let offer = ''
  let error: string | string[] = ''
  let confirm = false
  let editing = false
  let addressMode = ''
  let localOnly = false
  let loading = false
  let positioned = false
  let returnTo: string | undefined
  const rows = new Map<string, { node: HTMLElement, divider: HTMLElement, signature: string, release(): void }>()

  function saveEmail() {
    if (!email.value || !email.reportValidity()) return
    editing = false
    void chat.setAddress(email.value)
  }

  function showEmail() {
    const { typed, ask } = state.address
    const enabled = state.away?.email && ask && !identity.signedIn && (state.away.away || state.open)
    const mode = !enabled ? '' : typed && !editing ? typed : 'input'
    if (mode !== addressMode) {
      addressMode = mode
      address.replaceChildren()
      if (mode === 'input') {
        email.value = draftEmail || typed || ''
        draftEmail = ''
        emailLabel.replaceChildren(m.email, email)
        address.append(emailLabel, ok)
      } else if (mode) {
        address.append(m.also.replace('{email}', () => mode), button(m.change, () => {
          editing = true
          showEmail()
          email.focus()
        }))
      }
    }
    ok.hidden = !state.open
  }

  function showFiles() {
    if (shownFiles === selected) return
    shownFiles = selected
    files.replaceChildren(...selected.map((file, i) => {
      const remove = button('', () => {
        selected = selected.filter((_, index) => index !== i)
        error = ''
        render(locale)
        field.focus()
      })
      remove.append(authored(file.name), ' ×')
      label(remove, m.remove + ' ' + file.name)
      return remove
    }))
  }

  function add(list?: FileList | null) {
    if (!list?.length) return
    const next = [...selected, ...list]
    error = ''
    if (next.length > 10 || next.some(f => f.size > (10 << 20))
      || next.reduce((sum, f) => sum + f.size, 0) > (25 << 20)) error = m.limit
    else selected = next
    render(locale)
  }

  function send() {
    const text = field.value
    if (!text.trim() && !selected.length) return
    if (Array.from(text).length > 10000) {
      error = m.long
      return render(locale)
    }
    const value = address.contains(email) ? email.value : ''
    if (value) {
      if (!email.reportValidity()) return
      if (state.open) saveEmail()
    }
    const draft = { text, files: selected, email: state.open ? undefined : value }
    field.value = error = ''
    selected = []
    localOnly = false
    chat.send(draft)
    toEnd()
    field.focus()
  }

  picker.onchange = () => {
    add(picker.files)
    picker.value = ''
  }
  body.ondragover = e => e.preventDefault()
  body.ondrop = e => {
    e.preventDefault()
    if (writer.isConnected) add(e.dataTransfer?.files)
  }
  field.onpaste = e => {
    if (e.clipboardData?.files.length) {
      e.preventDefault()
      add(e.clipboardData.files)
    }
  }
  field.oninput = () => chat.typing(!!field.value.trim())
  field.onkeydown = e => {
    if (!field.readOnly && e.key === 'Enter' && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
      e.preventDefault()
      send()
    }
  }
  email.onkeydown = e => {
    if (e.key === 'Enter' && !e.isComposing && state.open) saveEmail()
  }

  function describe(node: HTMLElement, ticket: Ticket) {
    node.replaceChildren(authored(ticket.name), ' · ', authored(stateName(ticket.state, m)))
  }

  function showStart(focus: boolean) {
    const previous = (start.getRootNode() as ShadowRoot).activeElement
    const index = [...start.querySelectorAll('button')].findIndex(b => b === previous)
    function entry(preview: string, id?: string, unread?: boolean, ticket?: Ticket) {
      const item = button('', () => {
        returnTo = id
        if (id) chat.show(id)
        else chat.compose()
      }, id ? 'gw-item' : 'gw-new')
      if (ticket) {
        const summary = element('span')
        const title = element('span', 'gw-ticket')
        describe(title, ticket)
        summary.append(title)
        // A ticket without messages has the state as its preview in the server's language.
        if (preview && !Object.values(MESSAGES).some(words => stateName(ticket.state, words) === preview)) {
          summary.append(authored(preview))
        }
        item.append(summary)
      } else item.append(id ? authored(preview || m.chat) : preview)
      if (chat.failed(id)) item.append(element('strong', '', m.failed))
      if (unread) item.append(dot(m.unread))
      return item
    }
    const compose = entry(m.newMessage)
    let target = compose
    start.replaceChildren(compose)
    if (state.chats.length) start.append(element('h3', '', m.past))
    for (const c of state.chats) {
      const item = entry(c.preview, c.id, c.unread, c.ticket)
      if (c.id === returnTo) target = item
      start.append(item)
    }
    if (state.more) start.append(button(m.more, () => void chat.older()))
    if (!identity.signedIn && identity.available) {
      if (confirm) start.append(element('p', '', m.confirm))
      start.append(button(m.forget, async () => {
        if (!confirm) {
          confirm = true
          showStart(false)
          return
        }
        confirm = false
        drafts.clear()
        localOnly = !await chat.forget()
        render(locale)
      }))
      if (confirm) start.append(button(m.cancel, () => {
        confirm = false
        showStart(false)
        start.querySelector<HTMLButtonElement>('button:last-child')?.focus()
      }))
    }
    if (focus) target.focus()
    else if (index >= 0) start.querySelectorAll('button')[index]?.focus()
  }

  function sender(message: Delivered) {
    return message.name || (message.from === 'me' ? m.you : message.from === 'team' ? m.defaultTitle : m.other)
  }

  function row(message: Message) {
    const node = element('div', 'gw-row')
    const bubble = element('div', 'gw-bubble')
    const releases: (() => void)[] = []
    const divider = element('div', 'gw-day')
    node.append(divider)
    node.append(bubble)
    if (message.id) node.dataset.id = message.id
    if (message.status) {
      bubble.classList.add('gw-mine')
      bubble.append(authored(message.text ?? state.messages.flatMap(x => x.status ? [] : x.options ?? [])
        .find(o => o.id === message.choice)?.text ?? ''))
      for (const file of message.files) {
        const name = authored(file.name)
        name.className = 'gw-file'
        bubble.append(name)
      }
      if (message.status === 'sending') bubble.append(element('small', '', m.sending))
      else bubble.append(m.failed, button(m.retry, () => {
        chat.retry(message.sentId)
        toEnd()
      }))
    } else if (message.kind === 'state') {
      bubble.className = 'gw-state'
      bubble.append(authored(stateName(message.state, m)))
    } else {
      if (message.from === 'me') bubble.classList.add('gw-mine')
      const date = new Date(message.at * 1000)
      const time = element('time', '', date.toLocaleTimeString(format, { hour: '2-digit', minute: '2-digit' }))
      time.dateTime = date.toISOString()
      const name = sender(message)
      const by = element('small')
      by.append(message.name ? authored(name) : name, ' · ', time)
      bubble.append(by)
      if (message.kind !== 'text') bubble.append(message.kind === 'email' ? m.emailed : m.removed)
      else {
        const text = element('div', 'gw-text')
        text.dir = 'auto'
        text.append(message.html ? rich(message.html, message.text ?? '') : message.text ?? '')
        if (!text.textContent?.trim()) {
          for (const option of message.options ?? []) text.append(authored(option.text))
        }
        bubble.append(text)
        for (const file of message.files) {
          const { box, release } = attachment(file, chat, log, format, save)
          bubble.append(box)
          releases.push(release)
        }
      }
    }
    return { node, divider, release: () => releases.forEach(fn => fn()) }
  }

  function clearRows() {
    for (const item of rows.values()) item.release()
    rows.clear()
    content.replaceChildren()
    endTop = undefined
    positioned = false
    newest = undefined
    history = true
    arrivals.replaceChildren()
  }

  function toEnd() {
    log.scrollTop = log.scrollHeight
    endTop = log.scrollTop
  }

  function atEnd() {
    return log.scrollHeight - log.scrollTop - log.clientHeight <= 1
  }

  function read() {
    if (!state.opened || !state.open || !state.firstUnread || document.hidden || !log.isConnected || field.readOnly) return
    const area = log.getBoundingClientRect()
    const bounds = body.getBoundingClientRect()
    const top = Math.max(area.top, bounds.top, 0)
    const bottom = Math.min(area.bottom, bounds.bottom, window.innerHeight)
    if (bottom <= top) return
    for (let i = state.messages.length - 1; i >= 0; i--) {
      const message = state.messages[i]!
      if (message.status || !canMarkSeen(message)) continue
      if (BigInt(message.id) < BigInt(state.firstUnread)) continue
      const rect = rows.get(message.id)?.node.getBoundingClientRect()
      if (!rect?.height) continue
      // A sliver at the edge is not a read. Tall answers can fill the whole window.
      const visible = Math.min(rect.bottom, bottom) - Math.max(rect.top, top)
      if (visible >= Math.min(rect.height, bottom - top) - 0.5) return chat.seen(message.id)
    }
  }

  log.onscroll = async () => {
    // A programmatic scroll event may arrive after another layout change.
    if (log.scrollTop !== endTop) endTop = atEnd() ? log.scrollTop : undefined
    read()
    if (loading || !state.opened) return
    loading = true
    if (!log.scrollTop && state.older) await chat.older()
    else if (atEnd() && state.newer) await chat.newer()
    loading = false
  }
  body.onscroll = read
  document.addEventListener('visibilitychange', read)
  // Image loads and composer changes can move the bottom after rendering.
  const resize = new ResizeObserver(() => {
    if (state.opened && log.isConnected && (log.scrollTop === endTop || atEnd())) toEnd()
    read()
  })
  resize.observe(log)
  resize.observe(content)

  function announcement(message: Delivered, node: HTMLElement) {
    if (message.kind === 'state') return stateName(message.state, m)
    const name = sender(message)
    if (message.kind !== 'text') return name + ' ' + (message.kind === 'email' ? m.emailed : m.removed)
    const copy = node.querySelector('.gw-text')!.cloneNode(true) as HTMLElement
    for (const block of copy.querySelectorAll('p, ul, ol, li, blockquote, pre, br, hr, bdi')) {
      block.before('\n')
      block.after('\n')
    }
    return [name, copy.textContent, ...message.files.map(file => file.name)].join('\n')
  }

  function showMessages() {
    // The content may already have grown before the resize callback runs.
    const bottom = atEnd() || log.scrollTop === endTop
    const height = log.scrollHeight
    const top = log.scrollTop
    const first = content.firstElementChild as HTMLElement | null
    const firstId = first?.dataset.id
    const stale = new Set(rows.keys())
    const incoming: string[] = []
    let previousDay = ''
    let choices: Delivered['options']
    let cursor: Element | null = first
    // Keep controls and loaded pictures in place across refreshes.
    for (const message of state.messages) {
      const key = message.id ?? message.sentId
      const date = message.status ? '' : new Date(message.at * 1000).toLocaleDateString(format, { dateStyle: 'medium' })
      const day = date === previousDay ? '' : date
      previousDay = date
      if (!message.status && message.kind === 'text' && message.options?.length) choices = message.options
      if (message.choice && choices?.some(option => option.id === message.choice)) choices = undefined
      const signature = JSON.stringify([message, locale, format])
      stale.delete(key)
      let item = rows.get(key)
      if (item?.signature !== signature) {
        item?.release()
        const next = { ...row(message), signature }
        if (item) {
          if (cursor === item.node) cursor = next.node
          item.node.replaceWith(next.node)
        }
        rows.set(key, next)
        item = next
      }
      if (message.id && (newest === undefined || BigInt(message.id) > newest)) {
        newest = BigInt(message.id)
        if (!history) incoming.push(announcement(message, item.node))
      }
      if (item.divider.textContent !== day) item.divider.textContent = day
      if (cursor !== item.node) content.insertBefore(item.node, cursor)
      cursor = item.node.nextElementSibling
    }
    for (const key of stale) {
      const item = rows.get(key)!
      item.release()
      item.node.remove()
      rows.delete(key)
    }
    history = state.newer || newest === undefined
    if (incoming.length) arrivals.replaceChildren(incoming.join('\n'))
    const visible = state.newer ? undefined : choices
    const signature = JSON.stringify(visible ?? [])
    if (signature !== offer) {
      offer = signature
      options.replaceChildren()
      for (const option of visible ?? []) {
        const choice = button('', () => {
          chat.send({ choice: option.id })
          toEnd()
        })
        choice.append(authored(option.text))
        options.append(choice)
      }
    }
    const ticket = state.current?.ticket
    if (ticket) describe(heading, ticket)
    else heading.replaceChildren()
    closed.textContent = state.current?.closed && ticket?.state.category !== 'resolved' ? m.closed : ''
    typing.replaceChildren()
    if (state.typing) {
      const [before, after] = m.typing.split('{name}')
      typing.append(before!, authored(state.typing), after!)
    }
    if (!positioned && state.messages.some(x => !x.status)) {
      const unread = state.firstUnread && rows.get(state.firstUnread)
      log.scrollTop = unread ? top + unread.node.getBoundingClientRect().top - log.getBoundingClientRect().top : log.scrollHeight
      positioned = true
    } else if (firstId && rows.has(firstId) && rows.get(firstId)?.node !== content.firstElementChild) {
      log.scrollTop = top + log.scrollHeight - height
    } else if (bottom) toEnd()
    endTop = atEnd() ? log.scrollTop : undefined
    read()
  }

  function render(code: LocaleCode) {
    const changed = code !== locale
    locale = code
    const browser = navigator.language
    format = browser?.split('-')[0] === code.split('-')[0] ? browser : code
    m = MESSAGES[locale]
    launcher.querySelector('.gw-dot')?.remove()
    if (state.unread) launcher.append(dot(''))
    label(launcher, (state.opened ? m.closeLabel : m.openLabel) + (state.unread ? ', ' + m.unread : ''))
    if (!state.opened) return
    const problem = state.problem
    const lost = problem?.code === 'visitor_unknown'
    const next = problem?.code === 'blocked' ? 'blocked' : lost ? 'lost'
      : state.open ?? (state.composing ? 'new' : 'start')
    const active = (body.getRootNode() as ShadowRoot).activeElement
    const focused = active && body.contains(active)
    const moveFocus = !!active
    const navigation = next !== screen
    if (navigation) {
      const created = screen === 'new' && !!state.open && next === state.open
      localOnly = false
      if (next === 'start' && writer.isConnected) {
        drafts.set(screen, { text: field.value, files: selected, email: email.value || draftEmail, editing })
      }
      screen = next
      if (!created && !lost) {
        clearRows()
        const saved = drafts.get(next)
        drafts.delete(next)
        selected = saved?.files ?? []
        editing = saved?.editing ?? false
        confirm = false
        field.value = saved?.text ?? ''
        draftEmail = saved?.email ?? ''
        email.value = error = ''
        addressMode = ''
        address.replaceChildren()
      }
      if (next === 'blocked') body.replaceChildren(notice)
      else if (next === 'start') body.replaceChildren(away, notice, start)
      else if (lost) {
        field.readOnly = true
        body.replaceChildren(notice, log, field, button(m.newMessage, () => {
          if (identity.signedIn) chat.compose()
          else {
            drafts.clear()
            void chat.forget()
          }
        }, 'gw-new'))
      } else if (!created) {
        field.readOnly = false
        if (!writer.contains(field)) writer.prepend(field)
        body.replaceChildren(away, notice, heading, log, arrivals, options, closed, typing, address, files, writer)
      }
    }
    if (writer.isConnected) {
      const draft = chat.returned()
      if (draft) {
        field.value = [draft.text, field.value].filter(Boolean).join('\n')
        selected = [...draft.files, ...selected]
        if (draft.email) {
          if (address.contains(email)) email.value ||= draft.email
          else draftEmail ||= email.value || draft.email
        }
        error = draft.rejected
      }
    }
    const status = next === 'blocked' ? m.blocked : lost ? m.lost : identity.state === 'unknown' ? m.unknown
      : Array.isArray(error) ? error.join(', ') + ' — ' + m.program
      : error || (localOnly ? m.localOnly : problem?.code === 'daily' ? m.daily
        : problem?.retryAt ? m.limited.replace('{time}', new Date(problem.retryAt).toLocaleTimeString(format))
        : problem ? m.error : '')
    if (notice.textContent !== status) notice.textContent = status
    if (next === 'blocked') return
    if (lost) {
      showMessages()
      log.querySelectorAll('button').forEach(b => { b.hidden = true })
      body.querySelector('.gw-new')!.textContent = m.newMessage
      if (navigation && moveFocus) field.focus()
      return
    }
    const availability = state.away
    const back = availability?.back && new Date(availability.back)
    if (availability?.away && back) {
      const far = back.getTime() - Date.now() >= 6 * 86400000
      const day = back.toLocaleDateString(format, {
        weekday: 'long', ...(far ? { day: 'numeric', month: 'long' } : {}),
      })
      const time = back.toLocaleTimeString(format, { hour: '2-digit', minute: '2-digit' })
      away.textContent = m.returns.replace('{day}', day).replace('{time}', time)
    } else away.textContent = availability?.away ? m.away : ''
    if (next === 'start') return showStart(navigation && moveFocus)
    field.placeholder = m.write
    label(field, m.write)
    label(attach, m.attach)
    label(submit, m.send)
    label(log, m.chat)
    if (changed) shownFiles = undefined
    if (changed && addressMode === 'input') emailLabel.firstChild!.textContent = m.email
    else if (changed) addressMode = 'refresh'
    showEmail()
    showFiles()
    showMessages()
    if (navigation && moveFocus || focused && !body.contains(active)) field.focus({ preventScroll: true })
  }

  return {
    render,
    dispose() {
      drafts.clear()
      for (const [url, timer] of downloads) {
        clearTimeout(timer)
        URL.revokeObjectURL(url)
      }
      downloads.clear()
      resize.disconnect()
      document.removeEventListener('visibilitychange', read)
      clearRows()
    },
  }
}
