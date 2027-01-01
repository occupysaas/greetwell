// Vanilla TypeScript Shadow-DOM widget (zero dependencies, <= 25 KiB gzip).

import { LOCALE_NAMES, MESSAGES, resolveLocale, type LocaleCode } from './i18n'
import { asRecord, DEFAULT_PUBLIC_CONFIG, resolveSettings, type PublicWidgetConfig, type ResolvedWidgetSettings } from './settings'
import { createIdentity } from './identity'
import { createChat } from './chat'
import { createView } from './view'
import { buildStyles } from './styles'

export interface WidgetInstance {
  readonly host: HTMLDivElement
  readonly shadow: ShadowRoot
  open(): void
  close(): void
  toggle(): void
  isOpen(): boolean
  setLanguage(code: LocaleCode): void
  destroy(forget?: boolean): void
}

const SVG_NS = 'http://www.w3.org/2000/svg'

function makeIcon(paths: string[], label: string): SVGSVGElement {
  const svg = document.createElementNS(SVG_NS, 'svg')
  svg.setAttribute('width', '24')
  svg.setAttribute('height', '24')
  svg.setAttribute('viewBox', '0 0 24 24')
  svg.setAttribute('fill', 'none')
  svg.setAttribute('stroke', 'currentColor')
  svg.setAttribute('stroke-width', '2')
  svg.setAttribute('stroke-linecap', 'round')
  svg.setAttribute('stroke-linejoin', 'round')
  svg.setAttribute('aria-hidden', 'true')
  svg.setAttribute('focusable', 'false')
  if (label) svg.setAttribute('data-icon', label)
  for (const d of paths) {
    const p = document.createElementNS(SVG_NS, 'path')
    p.setAttribute('d', d)
    svg.appendChild(p)
  }
  return svg
}

function getFocusable(root: ParentNode): HTMLElement[] {
  return Array.from(
    root.querySelectorAll<HTMLElement>(
      'button:not([disabled]):not([hidden]), select:not([disabled]):not([hidden]), a[href], input:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
    ),
  ).filter((el) => !el.closest('[hidden]'))
}

export function mountWidget(settings: ResolvedWidgetSettings, container: HTMLElement = document.body): WidgetInstance {
  const existing = document.getElementById('greetwell-widget-root')
  if (existing) existing.remove()

  const host = document.createElement('div')
  host.id = 'greetwell-widget-root'
  host.setAttribute('data-greetwell-widget', '1')
  const shadow = host.attachShadow({ mode: 'open' })

  const styleEl = document.createElement('style')
  styleEl.textContent = buildStyles(settings)
  shadow.appendChild(styleEl)

  let activeLocale: LocaleCode = resolveLocale(
    settings.languageOverride,
    typeof navigator !== 'undefined' ? navigator.languages : undefined,
    settings.defaultLanguage,
    settings.languages,
  )
  let openState = false
  let lastTrigger: HTMLElement | null = null

  const root = document.createElement('div')
  root.className = 'gw-root'

  const liveRegion = document.createElement('div')
  liveRegion.className = 'gw-sr'
  liveRegion.setAttribute('role', 'status')
  liveRegion.setAttribute('aria-live', 'polite')
  liveRegion.setAttribute('aria-atomic', 'true')

  const panel = document.createElement('section')
  panel.className = 'gw-panel'
  panel.setAttribute('role', 'dialog')
  panel.setAttribute('aria-modal', 'true')
  panel.setAttribute('aria-labelledby', 'gw-dialog-title')
  panel.hidden = true

  const header = document.createElement('header')
  header.className = 'gw-header'
  const headerText = document.createElement('div')
  const titleEl = document.createElement('h2')
  titleEl.id = 'gw-dialog-title'
  titleEl.className = 'gw-title'
  const greetingEl = document.createElement('p')
  greetingEl.className = 'gw-greeting'
  headerText.append(titleEl, greetingEl)

  const closeBtn = document.createElement('button')
  closeBtn.type = 'button'
  closeBtn.className = 'gw-close'
  closeBtn.appendChild(makeIcon(['M18 6L6 18', 'M6 6l12 12'], 'close'))
  const back = document.createElement('button')
  back.type = 'button'
  back.className = 'gw-close gw-back'
  back.hidden = true
  header.append(back, headerText, closeBtn)

  const body = document.createElement('div')
  body.className = 'gw-body'
  const footer = document.createElement('footer')
  footer.className = 'gw-footer'
  const hintEl = document.createElement('span')
  const langWrap = document.createElement('label')
  langWrap.className = 'gw-lang-wrap'
  const langText = document.createElement('span')
  const langSelect = document.createElement('select')
  langSelect.className = 'gw-lang'
  for (const code of settings.languages) {
    const opt = document.createElement('option')
    opt.value = code
    opt.textContent = LOCALE_NAMES[code] ?? code
    langSelect.appendChild(opt)
  }
  langWrap.append(langText, langSelect)
  if (settings.languages.length <= 1) {
    langWrap.hidden = true
    langSelect.disabled = true
  }
  footer.append(hintEl, langWrap)
  panel.append(header, body, footer)

  const launcher = document.createElement('button')
  launcher.type = 'button'
  launcher.className = 'gw-launcher'
  launcher.setAttribute('aria-haspopup', 'dialog')
  launcher.setAttribute('aria-expanded', 'false')
  launcher.appendChild(
    makeIcon(['M4 6a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v9a2 2 0 0 1-2 2H9l-4 3v-3a2 2 0 0 1-1-1.73V6z'], 'chat'),
  )
  if (settings.hideDefaultLauncher) {
    launcher.hidden = true
  }

  root.append(liveRegion, panel, launcher)
  shadow.appendChild(root)
  container.appendChild(host)

  const identity = createIdentity(settings, () => {
    if (identity.state === 'unknown') update()
  })
  const chat = createChat({ identity, baseUrl: settings.baseUrl, onChange: update })
  const view = createView(body, launcher, chat, identity)

  back.onclick = () => chat.show()

  function update() {
    const m = MESSAGES[activeLocale]
    const state = chat.state
    const unavailable = state.problem?.code === 'blocked' || state.problem?.code === 'visitor_unknown'
    back.hidden = unavailable || !(state.open || state.composing)
    back.textContent = m.dir === 'rtl' ? '›' : '‹'
    back.setAttribute('aria-label', m.back)
    greetingEl.hidden = unavailable || !back.hidden
    titleEl.textContent = back.hidden ? (settings.title === 'Support' ? m.defaultTitle : settings.title) : m.chat
    view.render(activeLocale)
  }

  function applyLocale(code: LocaleCode) {
    activeLocale = code
    const m = MESSAGES[code] ?? MESSAGES.en
    root.setAttribute('dir', m.dir)
    root.setAttribute('lang', code)
    // Use admin title/greeting when customized, or localized fallback when matching English default.
    greetingEl.textContent = settings.greeting === 'Hi! How can we help?' ? m.defaultGreeting : settings.greeting
    closeBtn.setAttribute('aria-label', m.closeLabel)
    update()
    hintEl.textContent = m.keyboardHint
    langText.textContent = m.languageLabel
    langSelect.setAttribute('aria-label', m.languageLabel)
    langSelect.value = code
  }

  function open(trigger?: HTMLElement | null) {
    if (openState) return
    openState = true
    lastTrigger = trigger ?? (document.activeElement instanceof HTMLElement ? document.activeElement : launcher)
    panel.hidden = false
    launcher.setAttribute('aria-expanded', 'true')
    const m = MESSAGES[activeLocale] ?? MESSAGES.en
    liveRegion.textContent = m.openedStatus
    if (!chat.state.opened) closeBtn.focus()
    void identity.check()
    chat.opened()
  }

  function close() {
    if (!openState) return
    openState = false
    panel.hidden = true
    chat.closed()
    launcher.setAttribute('aria-expanded', 'false')
    const m = MESSAGES[activeLocale] ?? MESSAGES.en
    liveRegion.textContent = m.closedStatus
    if (lastTrigger && lastTrigger.isConnected && !lastTrigger.hidden) {
      lastTrigger.focus()
    } else if (!launcher.hidden) {
      launcher.focus()
    }
  }

  function toggle(trigger?: HTMLElement | null) {
    if (openState) close()
    else open(trigger)
  }

  const onLauncherClick = () => toggle(launcher)
  const onCloseClick = () => close()
  const onLangChange = () => {
    const next = langSelect.value as LocaleCode
    if (settings.languages.includes(next)) {
      applyLocale(next)
    }
  }

  const onKeyDown = (ev: KeyboardEvent) => {
    ev.stopPropagation()
    if (!openState) return
    if (ev.key === 'Escape') {
      ev.preventDefault()
      close()
      return
    }
    if (ev.key === 'Tab') {
      const focusable = getFocusable(panel)
      if (focusable.length === 0) return
      const first = focusable[0]!
      const last = focusable[focusable.length - 1]!
      const active = shadow.activeElement as HTMLElement | null
      if (focusable.length === 1) {
        ev.preventDefault()
        first.focus()
      } else if (ev.shiftKey && (active === first || !panel.contains(active))) {
        ev.preventDefault()
        last.focus()
      } else if (!ev.shiftKey && (active === last || !panel.contains(active))) {
        ev.preventDefault()
        first.focus()
      }
    }
  }

  launcher.addEventListener('click', onLauncherClick)
  closeBtn.addEventListener('click', onCloseClick)
  langSelect.addEventListener('change', onLangChange)
  root.addEventListener('keydown', onKeyDown)
  for (const type of ['keypress', 'keyup']) root.addEventListener(type, e => e.stopPropagation())

  // Bind optional custom launcher elements safely via try/catch querySelectorAll.
  const customTriggers: { el: Element; handler: (e: Event) => void }[] = []
  if (settings.customLauncherSelector) {
    try {
      const nodes = document.querySelectorAll(settings.customLauncherSelector)
      for (const el of nodes) {
        const handler = (e: Event) => {
          e.preventDefault()
          toggle(el instanceof HTMLElement ? el : null)
        }
        el.addEventListener('click', handler)
        customTriggers.push({ el, handler })
      }
    } catch {
      // Invalid host selector is safely ignored.
    }
  }

  if (chat.state.opened) open(launcher)
  applyLocale(activeLocale)

  return {
    host,
    shadow,
    open: () => open(launcher),
    close,
    toggle: () => toggle(launcher),
    isOpen: () => openState,
    setLanguage: (code) => {
      if (settings.languages.includes(code)) applyLocale(code)
    },
    destroy(forget = false) {
      view.dispose()
      chat.dispose()
      if (forget) void identity.forget()
      else identity.dispose()
      launcher.removeEventListener('click', onLauncherClick)
      closeBtn.removeEventListener('click', onCloseClick)
      langSelect.removeEventListener('change', onLangChange)
      root.removeEventListener('keydown', onKeyDown)
      for (const t of customTriggers) {
        t.el.removeEventListener('click', t.handler)
      }
      host.remove()
    },
  }
}

interface GreetwellWindow extends Window {
  greetwellSettings?: Record<string, unknown>
  intercomSettings?: Record<string, unknown>
  Greetwell?: ((cmd: string, arg?: unknown) => void) & { q?: [string, unknown][] }
  __greetwellScriptOrigin?: string
  __greetwellScriptCompat?: string
}

export async function bootFromBrowser() {
  if (typeof window === 'undefined' || typeof document === 'undefined') return
  const w = window as GreetwellWindow
  const scriptOrigin = w.__greetwellScriptOrigin || ''
  const scriptCompat = w.__greetwellScriptCompat || ''

  let currentServer: Partial<PublicWidgetConfig> = DEFAULT_PUBLIC_CONFIG
  const absent = Symbol()
  let given: { userJwt: unknown; pageJwt: unknown } | undefined
  let signedOut = false
  let instance: WidgetInstance | null = null

  const settings = (greetwellSettings: Record<string, unknown>) => resolveSettings({
    server: currentServer,
    greetwellSettings,
    intercomSettings: w.intercomSettings,
    scriptBaseUrl: scriptOrigin,
    scriptCompat,
  })

  const start = (override?: Record<string, unknown>) => {
    if (instance) {
      instance.destroy()
      instance = null
    }
    // Keep a supplied token across updates until the page changes users.
    const page = asRecord(w.greetwellSettings)
    const pageJwt = 'userJwt' in page ? page.userJwt : absent
    if (override && 'userJwt' in override) given = { userJwt: override.userJwt, pageJwt }
    else if (given && given.pageJwt !== pageJwt) given = undefined
    const mergedGw = { ...page, ...override }
    if (given) mergedGw.userJwt = given.userJwt
    const resolved = settings(mergedGw)
    if (!resolved.enabled) return
    // Showing the widget after shutdown must not sign the previous user back in.
    if (signedOut) resolved.userJwt = undefined
    instance = mountWidget(resolved)
  }

  const dispatch = (cmd: string, arg?: unknown) => {
    switch (cmd) {
      case 'show':
        if (!instance) start()
        instance?.open()
        break
      case 'hide':
        instance?.close()
        break
      case 'toggle':
        if (!instance) start()
        instance?.toggle()
        break
      case 'update':
      case 'boot':
        if (cmd === 'boot') given = undefined
        signedOut = false
        start(arg && typeof arg === 'object' ? (arg as Record<string, unknown>) : undefined)
        break
      case 'shutdown':
        given = undefined
        signedOut = true
        instance?.destroy(true)
        instance = null
        break
    }
  }

  const queued = Array.isArray(w.Greetwell?.q) ? [...w.Greetwell.q] : []
  const pending: [string, unknown][] = []
  const initial = new AbortController()
  let loading: AbortController | undefined = initial
  let retry: ReturnType<typeof setTimeout>

  async function load(signal: AbortSignal) {
    if (scriptOrigin) {
      try {
        const res = await fetch(`${scriptOrigin}/widget/config`, {
          method: 'GET', credentials: 'omit', headers: { Accept: 'application/json' }, signal,
        })
        if (signal.aborted) return
        if (res.status === 429) {
          const seconds = Number(res.headers.get('Retry-After'))
          if (seconds > 0) retry = setTimeout(() => load(signal), seconds * 1000)
          return
        }
        if (!res.ok) return
        const config = await res.json()
        if (signal.aborted || config.enabled === false) return
        currentServer = config
      } catch {
        // Fail closed if the site's permissions couldn't be checked.
        return
      }
    }
    w.Greetwell = dispatch
    start()
    for (const [cmd, arg] of pending.splice(0)) dispatch(cmd, arg)
  }

  // Shutdown takes effect even while settings are in flight.
  w.Greetwell = (cmd, arg) => {
    if (cmd === 'shutdown') {
      clearTimeout(retry)
      loading?.abort()
      loading = undefined
      // Forget the same visitor even when no widget has mounted yet.
      const last = pending.reverse().find(([name]) => name === 'boot' || name === 'update')
      const resolved = settings({ ...asRecord(w.greetwellSettings), ...asRecord(last?.[1]) })
      void createIdentity(resolved).forget()
      pending.length = 0
      dispatch(cmd)
    } else {
      pending.push([cmd, arg])
      if (!loading && cmd !== 'hide') {
        loading = new AbortController()
        void load(loading.signal)
      }
    }
  }
  for (const [cmd, arg] of queued) w.Greetwell(cmd, arg)
  if (!initial.signal.aborted) await load(initial.signal)
}

// Auto-boot when running in a real browser document (not during unit tests).
if (typeof window !== 'undefined' && typeof document !== 'undefined' && !(globalThis as { __GREETWELL_WIDGET_TEST__?: boolean }).__GREETWELL_WIDGET_TEST__) {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', () => { void bootFromBrowser() }, { once: true })
  } else {
    void bootFromBrowser()
  }
}
