import type { Schemas } from '../api/client'

export type Change = Schemas['LiveChange']

const address = '/api/greetwell/1/live'
const name = 'greetwell.live'
const listeners = new Set<(change: Change) => void>()

/** Calls back for each change, until the returned function is called. A change only
 * names something: ask the API for the rest. */
export function listen(then: (change: Change) => void) {
  listeners.add(then)
  return () => void listeners.delete(then)
}
const tell = (change: Change) => [...listeners].forEach((then) => then(change))

let stop: (() => void) | undefined

/** Follows what changes on the server. All tabs share one connection, because without
 * HTTP/2 a browser has only six for a site. `check` finds out whether the session is
 * over, when the server refuses a connection. */
export function start(check: () => Promise<void>) {
  if (stop) return
  const ending = new AbortController()
  const { signal } = ending
  const channel = new BroadcastChannel(name)
  channel.onmessage = ({ data }) => tell(data as Change)
  stop = () => {
    stop = undefined
    ending.abort()
    channel.close()
  }

  /** Stays connected until the signal. */
  const connect = () => new Promise<void>((done) => {
    let source: EventSource
    let timer: ReturnType<typeof setTimeout> | undefined
    let failures = 0
    const open = () => {
      source = new EventSource(address)
      source.onmessage = ({ data }) => {
        failures = 0
        const change = JSON.parse(data as string) as Change
        tell(change)
        channel.postMessage(change)
      }
      // After a lost connection the browser tries again by itself, but not after an
      // answer such as 401 or 502.
      source.onerror = () => {
        if (source.readyState !== EventSource.CLOSED) return
        void check()
        timer = setTimeout(open, Math.min(30_000, 1000 * 2 ** failures++) * (0.5 + Math.random() / 2))
      }
    }
    open()
    signal.addEventListener('abort', () => {
      clearTimeout(timer)
      source.close()
      done()
    })
  })
  // One tab has the lock and the connection. When it closes, the next one gets both.
  // Browsers have locks only with HTTPS, and on this computer.
  if (navigator.locks) navigator.locks.request(name, { signal }, connect).catch(() => {})
  else void connect()
}
export const end = () => stop?.()
