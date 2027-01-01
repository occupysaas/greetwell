import type { Identity } from './identity'

type Signal = { kind: 'changed' } | { kind: 'typing', chat: string, name: string, typing: boolean }
type State = 'connecting' | 'live' | 'polling' | 'stopped'

interface Options {
  request: Identity['request']
  onEvent(event: Signal): void
  onState(state: State): void
}

export function createStream({ request, onEvent, onState }: Options) {
  let running = false
  let connection: AbortController | undefined
  let delay = 1000
  let retry: ReturnType<typeof setTimeout>
  let quiet: ReturnType<typeof setTimeout> | undefined
  let poll: ReturnType<typeof setInterval> | undefined

  function disconnect() {
    connection?.abort()
    connection = undefined
    clearTimeout(retry)
  }

  function stopPolling() {
    clearTimeout(quiet)
    clearInterval(poll)
    quiet = poll = undefined
  }

  function fallback() {
    if (poll !== undefined) return
    clearTimeout(quiet)
    onState('polling')
    poll = setInterval(() => onEvent({ kind: 'changed' }), 15000)
  }

  function frame(data: string) {
    let event: Signal
    try {
      event = JSON.parse(data)
    } catch {
      return
    }
    if (event?.kind === 'changed' || event?.kind === 'typing') onEvent(event)
  }

  async function connect() {
    disconnect()
    if (!running || document.hidden) return
    connection = new AbortController()
    const { signal } = connection
    if (poll === undefined) onState('connecting')
    // A failing proxy can reject many requests within one quiet period.
    quiet ??= setTimeout(fallback, 10000)
    retry = setTimeout(connect, 60000)
    try {
      const response = await request('/widget/live', { signal })
      if (signal.aborted) return
      if (response.status === 429) {
        fallback()
        return
      }
      if (!response.ok || !response.body) throw Error()
      const reader = response.body.getReader()
      signal.addEventListener('abort', () => { void reader.cancel().catch(() => {}) })
      const decoder = new TextDecoder()
      let buffer = ''
      let first = true
      while (!signal.aborted) {
        const { done, value } = await reader.read()
        if (signal.aborted || done) break
        if (!value.length) continue
        if (first) {
          first = false
          delay = 1000
          stopPolling()
          onState('live')
        }
        // A sleeping laptop can lose its socket without a read error.
        clearTimeout(retry)
        retry = setTimeout(connect, 60000)
        buffer += decoder.decode(value, { stream: true })
        const frames = buffer.split(/\r?\n\r?\n/)
        buffer = frames.pop()!
        for (const part of frames) {
          const lines = part.split(/\r?\n/).filter(line => line.startsWith('data:'))
          if (lines.length) frame(lines.map(line => line.slice(5)).join('\n'))
        }
      }
    } catch {
      // A failed request and a closed stream have the same retry policy.
    }
    if (signal.aborted) return
    disconnect()
    quiet ??= setTimeout(fallback, 10000)
    const jitter = Math.floor(Math.random() * 4000)
    retry = setTimeout(connect, Math.min(30000, delay + jitter))
    delay = Math.min(30000, delay * 2)
  }

  function visibility() {
    stopPolling()
    delay = 1000
    void connect()
    if (document.hidden) onState('stopped')
  }

  return {
    start() {
      if (running) return
      running = true
      document.addEventListener('visibilitychange', visibility)
      visibility()
    },
    stop() {
      running = false
      stopPolling()
      document.removeEventListener('visibilitychange', visibility)
      disconnect()
      onState('stopped')
    },
  }
}
