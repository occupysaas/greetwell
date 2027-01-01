// @vitest-environment happy-dom
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { gzipSync } from 'node:zlib'
import { afterEach, beforeEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { resolveLocale } from '../src/i18n'
import { contrastInk, DEFAULT_PUBLIC_CONFIG, resolveSettings, sanitizeSelector } from '../src/settings'
import { bootFromBrowser, mountWidget, type WidgetInstance } from '../src/widget'

const here = dirname(fileURLToPath(import.meta.url))

vi.hoisted(() => {
  ;(globalThis as { __GREETWELL_WIDGET_TEST__?: boolean }).__GREETWELL_WIDGET_TEST__ = true
})

beforeEach(() => {
  vi.stubGlobal('fetch', async () => Response.json({ away: false, email: false }))
})

let active: WidgetInstance | null = null
afterEach(() => {
  active?.destroy()
  active = null
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

describe('W1 widget settings & Intercom compatibility adapter', () => {
  it('ignores window.intercomSettings unless explicitly opted in', () => {
    const out = resolveSettings({
      server: { ...DEFAULT_PUBLIC_CONFIG, intercom_compat: false, position: 'right' },
      intercomSettings: { alignment: 'left', horizontal_padding: 80, language_override: 'he' },
    })
    expect(out.position).toBe('right')
    expect(out.horizontalPadding).toBe(20)
    expect(out.languageOverride).toBeNull()
  })

  it('keeps a greeting that an administrator left empty', () => {
    expect(resolveSettings({ server: { ...DEFAULT_PUBLIC_CONFIG, greeting: '' } }).greeting).toBe('')
    expect(resolveSettings({ server: {} }).greeting).not.toBe('')
  })

  it('accepts and sanitizes the 7 documented window.intercomSettings keys when opted in', () => {
    const out = resolveSettings({
      server: { ...DEFAULT_PUBLIC_CONFIG, intercom_compat: true },
      intercomSettings: {
        app_id: 'abc_123',
        alignment: 'left',
        horizontal_padding: 44.6,
        vertical_padding: 999,
        custom_launcher_selector: '#help-btn',
        hide_default_launcher: true,
        language_override: 'he',
      },
    })
    expect(out.appId).toBe('abc_123')
    expect(out.position).toBe('left')
    expect(out.horizontalPadding).toBe(45)
    expect(out.verticalPadding).toBe(200)
    expect(out.customLauncherSelector).toBe('#help-btn')
    expect(out.hideDefaultLauncher).toBe(true)
    expect(out.languageOverride).toBe('he')
  })

  it('rejects hostile or malformed values in intercomSettings and greetwellSettings', () => {
    expect(sanitizeSelector('<img src=x onerror=alert(1)>')).toBe('')
    expect(sanitizeSelector('javascript:alert(1)')).toBe('')
    const out = resolveSettings({
      server: { ...DEFAULT_PUBLIC_CONFIG, intercom_compat: true },
      greetwellSettings: {
        accentColor: 'url(javascript:alert(1))',
        position: 'top',
        title: 'Help\u202eDesk',
        horizontalPadding: Number.NaN,
      },
      intercomSettings: {
        app_id: 'bad id; drop table',
        custom_launcher_selector: 'a{color:red}',
        language_override: 'xx-INVALID',
      },
    })
    expect(out.accentColor).toBe('#1a56db')
    expect(out.position).toBe('right')
    expect(out.title).toBe('HelpDesk')
    expect(out.horizontalPadding).toBe(20)
    expect(out.appId).toBe('')
    expect(out.customLauncherSelector).toBe('')
    expect(out.languageOverride).toBeNull()
  })

  it('resolves locales including RTL Hebrew and WCAG contrast ink', () => {
    expect(resolveLocale('he', ['en-US'], 'en', ['en', 'he'])).toBe('he')
    expect(resolveLocale(null, ['pt-PT'], 'en', ['en', 'pt-BR'])).toBe('pt-BR')
    expect(contrastInk('#1a56db')).toBe('#ffffff')
    expect(contrastInk('#ffffff')).toBe('#111827')
  })
})

describe('W1 Shadow DOM shell, XSS safety, RTL & keyboard navigation', () => {
  it('mounts in Shadow DOM, renders untrusted title/greeting via textContent, and supports Escape', () => {
    const cfg = resolveSettings({
      server: {
        ...DEFAULT_PUBLIC_CONFIG,
        title: '<script>window.__xss=1</script>',
        greeting: '<img src=x onerror=alert(1)>',
        default_language: 'he',
        languages: ['en', 'he'],
      },
      greetwellSettings: { language: 'he' },
    })
    active = mountWidget(cfg)
    expect(active.shadow.querySelector('script')).toBeNull()
    expect(active.shadow.querySelector('img')).toBeNull()
    expect(active.shadow.querySelector('.gw-title')?.textContent).toBe('<script>window.__xss=1</script>')
    expect(active.shadow.querySelector('.gw-root')?.getAttribute('dir')).toBe('rtl')

    const launcher = active.shadow.querySelector<HTMLButtonElement>('.gw-launcher')!
    const panel = active.shadow.querySelector<HTMLElement>('.gw-panel')!
    expect(panel.hidden).toBe(true)
    launcher.click()
    expect(panel.hidden).toBe(false)
    expect(launcher.getAttribute('aria-expanded')).toBe('true')

    panel.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, composed: true }))
    expect(panel.hidden).toBe(true)
    expect(launcher.getAttribute('aria-expanded')).toBe('false')
  })

  it('traps Tab focus inside single-language dialog without leaking to hidden select', () => {
    const cfg = resolveSettings({
      server: { ...DEFAULT_PUBLIC_CONFIG, default_language: 'en', languages: ['en'] },
    })
    active = mountWidget(cfg)
    const select = active.shadow.querySelector<HTMLSelectElement>('.gw-lang')!
    expect(select.disabled).toBe(true)
    active.open()

    const back = active.shadow.querySelector<HTMLButtonElement>('.gw-back')!
    expect(active.shadow.activeElement).toBe(active.shadow.querySelector('textarea'))
    const last = active.shadow.querySelector<HTMLButtonElement>('.gw-send')!
    last.focus()

    const tabEv = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, composed: true, cancelable: true })
    last.dispatchEvent(tabEv)
    expect(tabEv.defaultPrevented).toBe(true)
    expect(active.shadow.activeElement).toBe(back)

    const shiftTabEv = new KeyboardEvent('keydown', { key: 'Tab', shiftKey: true, bubbles: true, composed: true, cancelable: true })
    back.dispatchEvent(shiftTabEv)
    expect(shiftTabEv.defaultPrevented).toBe(true)
    expect(active.shadow.activeElement).toBe(last)
  })

  it('fails closed in bootFromBrowser on CORS rejection, HTTP 403/500, or enabled:false', async () => {
    const w = window as Window & { __greetwellScriptOrigin?: string }
    const origFetch = globalThis.fetch
    w.__greetwellScriptOrigin = 'https://support.example.com'
    try {
      // 1. Cross-origin CORS rejection throws TypeError in real browsers -> must NOT mount.
      globalThis.fetch = vi.fn().mockRejectedValue(new TypeError('Failed to fetch')) as unknown as typeof fetch
      await bootFromBrowser()
      expect(document.getElementById('greetwell-widget-root')).toBeNull()

      // 2. HTTP 403 -> must NOT mount.
      globalThis.fetch = vi.fn().mockResolvedValue(new Response('', { status: 403 })) as unknown as typeof fetch
      await bootFromBrowser()
      expect(document.getElementById('greetwell-widget-root')).toBeNull()

      // 3. HTTP 500 -> must NOT mount.
      globalThis.fetch = vi.fn().mockResolvedValue(new Response('', { status: 500 })) as unknown as typeof fetch
      await bootFromBrowser()
      expect(document.getElementById('greetwell-widget-root')).toBeNull()

      // 4. HTTP 200 with enabled: false -> must NOT mount.
      globalThis.fetch = vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ ...DEFAULT_PUBLIC_CONFIG, enabled: false }), { status: 200 }),
      ) as unknown as typeof fetch
      await bootFromBrowser()
      expect(document.getElementById('greetwell-widget-root')).toBeNull()
    } finally {
      globalThis.fetch = origFetch
      delete w.__greetwellScriptOrigin
    }
  })

  it('binds custom_launcher_selector and honors hideDefaultLauncher', () => {
    const customBtn = document.createElement('button')
    customBtn.id = 'site-help'
    document.body.appendChild(customBtn)
    const cfg = resolveSettings({
      server: { ...DEFAULT_PUBLIC_CONFIG, intercom_compat: true },
      intercomSettings: { custom_launcher_selector: '#site-help', hide_default_launcher: true },
    })
    active = mountWidget(cfg)
    expect(active.shadow.querySelector<HTMLButtonElement>('.gw-launcher')!.hidden).toBe(true)
    expect(active.isOpen()).toBe(false)
    customBtn.click()
    expect(active.isOpen()).toBe(true)
  })
})

describe('W1 download size budgets (<= 3 KiB loader, <= 25 KiB widget gzip)', () => {
  const distDir = resolve(here, '../dist')
  beforeAll(async () => {
    // Ensure fresh build exists before asserting exact byte budgets.
    await import('../build.mjs')
  })

  it('keeps loader.js <= 3 KiB gzip and widget.js <= 25 KiB gzip', () => {
    const loaderGz = gzipSync(readFileSync(resolve(distDir, 'loader.js')), { level: 9 }).byteLength
    const widgetGz = gzipSync(readFileSync(resolve(distDir, 'widget.js')), { level: 9 }).byteLength
    expect(loaderGz).toBeGreaterThan(100)
    expect(loaderGz).toBeLessThanOrEqual(3 * 1024)
    expect(widgetGz).toBeGreaterThan(500)
    expect(widgetGz).toBeLessThanOrEqual(25 * 1024)
  })
})

it.each(['left', 'right'] as const)('uses configured %s placement and contrasting writing colours on narrow screens', position => {
  const dark = position === 'left'
  const backgroundColor = dark ? '#111111' : '#ffffff'
  active = mountWidget({ ...resolveSettings({ server: {} }), position, backgroundColor, accentColor: '#235689' })
  active.open()
  const css = active.shadow.querySelector('style')!.textContent
  expect(css).toContain(position + ': 20px')
  expect(css).toContain('background: #235689')
  expect(css).toContain('height: 100dvh')
  expect(css).toContain('width: 100%')
  expect(active.shadow.querySelector('textarea')).toBeTruthy()
  expect(css).toContain('color: ' + contrastInk(backgroundColor))
})

describe('waiting for widget settings', () => {
  const w = window as Window & {
    __greetwellScriptOrigin?: string
    greetwellSettings?: { baseUrl: string }
    Greetwell?: (cmd: string, arg?: unknown) => void
  }
  const root = () => document.getElementById('greetwell-widget-root')
  const busy = () => new Response(null, { status: 429, headers: { 'Retry-After': '5' } })
  beforeEach(() => {
    vi.useFakeTimers()
    w.__greetwellScriptOrigin = 'https://support.example.com'
    delete w.Greetwell
  })
  afterEach(() => {
    w.Greetwell?.('shutdown')
    delete w.Greetwell
    delete w.__greetwellScriptOrigin
    delete w.greetwellSettings
    localStorage.clear()
    sessionStorage.clear()
    vi.useRealTimers()
  })

  it.each(['queued', 'request', 'timer', 'override'])('forgets the saved visitor on shutdown during %s', async phase => {
    const origin = phase === 'request' ? w.__greetwellScriptOrigin! : 'https://chat.example.com'
    if (phase !== 'request' && phase !== 'override') w.greetwellSettings = { baseUrl: origin + '/' }
    localStorage.setItem('greetwell.visitor:' + origin, 'gwv_previous')
    sessionStorage.setItem('greetwell.chat:' + origin, JSON.stringify({ open: true, id: '4' }))
    const pending = Promise.withResolvers<Response>()
    let configs = 0
    const request = vi.fn(async (url: string, init: RequestInit) => {
      if (init.method === 'DELETE') return new Response(null, { status: 204 })
      if (!url.endsWith('/config')) return Response.json({ away: false })
      if (++configs === 1 && phase !== 'queued') return phase === 'timer' ? busy() : pending.promise
      return Response.json(DEFAULT_PUBLIC_CONFIG)
    })
    vi.stubGlobal('fetch', request)
    if (phase === 'queued') w.Greetwell = Object.assign(vi.fn(), { q: [['shutdown']] })
    const boot = bootFromBrowser()
    if (phase === 'timer') await boot
    if (phase === 'override') w.Greetwell!('boot', { baseUrl: origin })
    if (phase !== 'queued') w.Greetwell!('shutdown')
    expect(localStorage.getItem('greetwell.visitor:' + origin)).toBeNull()
    expect(sessionStorage.getItem('greetwell.chat:' + origin)).toBeNull()
    const deletes = request.mock.calls.filter(([, init]) => init.method === 'DELETE')
    expect(deletes).toHaveLength(1)
    expect(deletes[0]![0]).toBe(origin + '/widget/visitor')
    expect(new Headers(deletes[0]![1].headers).get('Authorization')).toBe('Bearer gwv_previous')
    pending.resolve(Response.json(DEFAULT_PUBLIC_CONFIG))
    await boot
    await vi.advanceTimersByTimeAsync(5000)
    expect(root()).toBeNull()
    expect(configs).toBe(phase === 'queued' ? 0 : 1)
    if (phase === 'timer') w.Greetwell!('boot')
    w.Greetwell!('show')
    await vi.advanceTimersByTimeAsync(0)
    expect(root()?.shadowRoot?.querySelector<HTMLElement>('[role=dialog]')?.hidden).toBe(false)
  })

  it('queues show and retries only after Retry-After', async () => {
    const request = vi.fn().mockResolvedValueOnce(busy()).mockResolvedValueOnce(Response.json(DEFAULT_PUBLIC_CONFIG))
      .mockResolvedValue(Response.json({ away: false }))
    vi.stubGlobal('fetch', request)
    const boot = bootFromBrowser()
    w.Greetwell!('show')
    await boot
    await vi.advanceTimersByTimeAsync(4999)
    expect(request).toHaveBeenCalledTimes(1)
    expect(root()).toBeNull()
    await vi.advanceTimersByTimeAsync(1)
    expect(root()?.shadowRoot?.querySelector<HTMLElement>('[role=dialog]')?.hidden).toBe(false)
  })

  it.each(['timer', 'request', 'late 429'])('shutdown cancels a pending %s', async phase => {
    const pending = Promise.withResolvers<Response>()
    const request = vi.fn().mockResolvedValueOnce(busy()).mockReturnValue(pending.promise)
    vi.stubGlobal('fetch', request)
    await bootFromBrowser()
    if (phase !== 'timer') await vi.advanceTimersByTimeAsync(5000)
    w.Greetwell!('shutdown')
    pending.resolve(phase === 'late 429' ? busy() : Response.json(DEFAULT_PUBLIC_CONFIG))
    await vi.advanceTimersByTimeAsync(10000)
    expect(request).toHaveBeenCalledTimes(phase === 'timer' ? 1 : 2)
    expect(root()).toBeNull()
  })
})
