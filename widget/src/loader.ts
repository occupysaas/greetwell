// Tiny zero-dependency Greetwell widget bootstrap loader (budget: <= 3 KiB gzip).
// Discovers origin from its own <script> tag, queues early window.Greetwell() calls,
// and loads /widget/widget.js asynchronously.

;(function () {
  if (typeof window === 'undefined' || typeof document === 'undefined') return
  const w = window as Window & {
    __greetwellWidgetLoaded?: boolean
    __greetwellScriptOrigin?: string
    __greetwellScriptCompat?: string
    greetwellSettings?: { baseUrl?: string; compat?: string }
    Greetwell?: ((cmd: string, arg?: unknown) => void) & { q?: [string, unknown][] }
  }
  if (w.__greetwellWidgetLoaded) return
  w.__greetwellWidgetLoaded = true

  const cur = document.currentScript as HTMLScriptElement | null
  let origin = ''
  if (cur && cur.src) {
    try {
      const u = new URL(cur.src, window.location.href)
      if (u.protocol === 'https:' || u.protocol === 'http:') origin = u.origin
    } catch {
      origin = ''
    }
  }
  if (!origin && w.greetwellSettings && typeof w.greetwellSettings.baseUrl === 'string') {
    try {
      const u = new URL(w.greetwellSettings.baseUrl)
      if (u.protocol === 'https:' || u.protocol === 'http:') origin = u.origin
    } catch {
      origin = ''
    }
  }
  if (!origin) return

  w.__greetwellScriptOrigin = origin
  const compatAttr = cur?.getAttribute('data-compat') || ''
  if (compatAttr) w.__greetwellScriptCompat = compatAttr

  let injected = false
  const load = () => {
    if (injected) return
    injected = true
    const s = document.createElement('script')
    s.src = `${origin}/widget/widget.js`
    s.async = true
    s.defer = true
    ;(document.head || document.documentElement).appendChild(s)
  }

  if (typeof w.Greetwell !== 'function') {
    const stub = function (cmd: string, arg?: unknown) {
      stub.q.push([cmd, arg])
      if (cmd === 'show' || cmd === 'toggle' || cmd === 'boot') load()
    } as ((cmd: string, arg?: unknown) => void) & { q: [string, unknown][] }
    stub.q = []
    w.Greetwell = stub
  }

  const idle = (w as Window & { requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => void }).requestIdleCallback
  if (typeof idle === 'function') {
    idle(load, { timeout: 1500 })
  } else {
    setTimeout(load, 0)
  }
})()
