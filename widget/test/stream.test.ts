// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createStream } from '../src/stream'

const request = vi.fn<(path: string, init?: RequestInit) => Promise<Response>>()
const onEvent = vi.fn()
const onState = vi.fn()
const tick = (ms = 0) => vi.advanceTimersByTimeAsync(ms)
let stream: ReturnType<typeof createStream>
let body: ReadableStreamDefaultController<Uint8Array>

function hide(hidden: boolean) {
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(hidden)
  document.dispatchEvent(new Event('visibilitychange'))
}

beforeEach(() => {
  vi.useFakeTimers()
  request.mockImplementation(async () => new Response(new ReadableStream({ start(c) { body = c } })))
  stream = createStream({ request, onEvent, onState })
})

afterEach(() => {
  stream.stop()
  vi.restoreAllMocks()
  vi.clearAllMocks()
  vi.useRealTimers()
})

it('reads split UTF-8 and frames, ignoring heartbeats', async () => {
  stream.start()
  await tick()
  const bytes = new TextEncoder().encode(': beat\n\ndata: {"kind":"typing","chat":"1","name":"Zoë","typing":true}\r\n\r\ndata: {"kind":"changed"}\n\n')
  for (const byte of bytes) body.enqueue(Uint8Array.of(byte))
  await tick()
  expect(onEvent.mock.calls).toEqual([[{ kind: 'typing', chat: '1', name: 'Zoë', typing: true }], [{ kind: 'changed' }]])
})

it('polls after ten silent seconds and reconnects after sixty even after a heartbeat', async () => {
  stream.start()
  await tick(9999)
  expect(onState).not.toHaveBeenCalledWith('polling')
  await tick(1)
  expect(onState).toHaveBeenCalledWith('polling')
  onEvent.mockClear()
  await tick(30000)
  expect(onEvent).toHaveBeenCalledTimes(2)
  body.enqueue(new TextEncoder().encode(': beat\n\n'))
  await tick(59999)
  expect(request).toHaveBeenCalledOnce()
  await tick(1)
  expect(request).toHaveBeenCalledTimes(2)
  expect(request.mock.calls[0]![1]?.signal?.aborted).toBe(true)
})

it('polls on 429 and releases every connection and timer when hidden or stopped', async () => {
  request.mockResolvedValueOnce(new Response(null, { status: 429 }))
  stream.start()
  await tick(15000)
  expect(onEvent).toHaveBeenCalledWith({ kind: 'changed' })
  hide(true)
  await tick(90000)
  expect(request).toHaveBeenCalledOnce()
  hide(false)
  await tick()
  expect(request).toHaveBeenCalledTimes(2)
  hide(true)
  expect(request.mock.calls[1]![1]?.signal?.aborted).toBe(true)
  hide(false)
  stream.stop()
  expect(request.mock.calls[2]![1]?.signal?.aborted).toBe(true)
  await tick(90000)
  expect(request).toHaveBeenCalledTimes(3)
})

it('backs off on disconnects up to thirty seconds', async () => {
  vi.spyOn(Math, 'random').mockReturnValue(0)
  request.mockImplementation(async () => { throw Error() })
  stream.start()
  for (const seconds of [1, 2, 4, 8, 16, 30, 30]) {
    const count = request.mock.calls.length
    await tick(seconds * 1000 - 1)
    expect(request).toHaveBeenCalledTimes(count)
    await tick(1)
    expect(request).toHaveBeenCalledTimes(count + 1)
  }
})

it('polls across immediate failures and stops on the first byte', async () => {
  vi.spyOn(Math, 'random').mockReturnValue(0)
  for (let i = 0; i < 6; i++) request.mockResolvedValueOnce(new Response(null, { status: 502 }))
  stream.start()
  await tick(9999)
  expect(onState).not.toHaveBeenCalledWith('polling')
  await tick(1)
  expect(onState).toHaveBeenCalledWith('polling')
  await tick(51000)
  expect(onEvent).toHaveBeenCalledTimes(3)
  body.enqueue(Uint8Array.of(58))
  await tick(30000)
  expect(onEvent).toHaveBeenCalledTimes(3)
})

it('spreads reconnects with jitter and caps waits at thirty seconds', async () => {
  vi.spyOn(Math, 'random').mockReturnValue(0.5)
  request.mockImplementation(async () => { throw Error() })
  stream.start()
  for (const seconds of [3, 4, 6, 10, 18, 30]) {
    const count = request.mock.calls.length
    await tick(seconds * 1000 - 1)
    expect(request).toHaveBeenCalledTimes(count)
    await tick(1)
    expect(request).toHaveBeenCalledTimes(count + 1)
  }
})
