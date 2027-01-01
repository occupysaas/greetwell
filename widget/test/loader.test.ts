import { afterEach, beforeEach, expect, it, vi } from 'vitest'

const url = 'https://support.example.com/widget/widget.js'

beforeEach(() => {
  vi.resetModules()
  const script = document.createElement('script')
  script.src = 'https://support.example.com/widget/loader.js'
  Object.defineProperty(document, 'currentScript', { configurable: true, value: script })
  vi.stubGlobal('requestIdleCallback', (load: () => void) => load())
  vi.spyOn(document.head, 'appendChild').mockImplementation(node => node)
})

afterEach(() => {
  Reflect.deleteProperty(document, 'currentScript')
  for (const key of ['Greetwell', '__greetwellWidgetLoaded', '__greetwellScriptOrigin']) Reflect.deleteProperty(window, key)
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it('uses a TrustedScriptURL restricted to the widget beside the loader', async () => {
  const trusted = { toString: () => url }
  const createScriptURL = vi.fn(() => trusted)
  const createPolicy = vi.fn((_name: string, _rules: { createScriptURL: (url: string) => string }) => ({ createScriptURL }))
  vi.stubGlobal('trustedTypes', { createPolicy })
  const src = vi.spyOn(HTMLScriptElement.prototype, 'src', 'set').mockImplementation(() => {})
  await import('../src/loader')
  expect(src).toHaveBeenCalledWith(trusted)
  const rules = createPolicy.mock.calls[0]![1]
  expect(rules.createScriptURL(url)).toBe(url)
  expect(() => rules.createScriptURL('https://other.example.com/script.js')).toThrow()
})

it('still loads on sites that restrict policy names but allow ordinary script URLs', async () => {
  vi.stubGlobal('trustedTypes', { createPolicy() { throw new TypeError('Policy not allowed') } })
  const src = vi.spyOn(HTMLScriptElement.prototype, 'src', 'set').mockImplementation(() => {})
  await import('../src/loader')
  expect(src).toHaveBeenCalledWith(url)
})
