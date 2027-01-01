import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'
import { end, listen, start, type Change } from './connection'
import { useLive } from './useLive'

class FakeSource {
  static all: FakeSource[] = []
  static CLOSED = 2
  readyState = 1
  onmessage?: (event: { data: string }) => void
  onerror?: () => void
  constructor(readonly url: string) {
    FakeSource.all.push(this)
  }
  close = () => (this.readyState = 2)
  send = (change: Change) => this.onmessage?.({ data: JSON.stringify(change) })
  refuse() {
    this.close()
    this.onerror?.()
  }
}
const check = vi.fn(async () => {})
beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('EventSource', FakeSource)
  FakeSource.all = []
  check.mockClear()
  start(check)
})
afterEach(() => {
  end()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('passes changes on, and connects again when it was refused', () => {
  const got: Change[] = []
  const forget = listen((c) => got.push(c))
  start(check) // a second time does nothing
  expect(FakeSource.all).toHaveLength(1)
  FakeSource.all[0]!.send({ kind: 'contact', id: 'a' })
  expect(got).toEqual([{ kind: 'contact', id: 'a' }])

  FakeSource.all[0]!.onerror!() // the browser is trying by itself
  vi.advanceTimersByTime(60_000)
  expect(FakeSource.all).toHaveLength(1)
  FakeSource.all[0]!.refuse()
  expect(check).toHaveBeenCalledOnce()
  vi.advanceTimersByTime(1000)
  expect(FakeSource.all).toHaveLength(2)

  FakeSource.all[1]!.refuse()
  end()
  vi.advanceTimersByTime(60_000)
  expect(FakeSource.all).toHaveLength(2)
  forget()
})

it('asks again soon, but not all the time', () => {
  const then = vi.fn()
  const scope = effectScope()
  scope.run(() => useLive((c) => c.id === 'a', then))
  const { send } = FakeSource.all[0]!
  send({ kind: 'contact', id: 'b' })
  vi.advanceTimersByTime(5000)
  expect(then).not.toHaveBeenCalled()
  for (let i = 0; i < 10; i++) send({ kind: 'contact', id: 'a' })
  vi.advanceTimersByTime(400)
  expect(then).toHaveBeenCalledTimes(1)
  send({ kind: 'contact', id: 'a' })
  vi.advanceTimersByTime(1000)
  expect(then).toHaveBeenCalledTimes(1)
  vi.advanceTimersByTime(2000)
  expect(then).toHaveBeenCalledTimes(2)

  vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
  send({ kind: 'resync' })
  vi.advanceTimersByTime(60_000)
  expect(then).toHaveBeenCalledTimes(2)
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
  document.dispatchEvent(new Event('visibilitychange'))
  vi.advanceTimersByTime(400)
  expect(then).toHaveBeenCalledTimes(3)
  send({ kind: 'resync' })
  scope.stop()
  vi.advanceTimersByTime(60_000)
  expect(then).toHaveBeenCalledTimes(3)
})

it('shows typing only here until stopped, a message arrives or eight seconds pass', async () => {
  const { useVisitorTyping } = await import('./usePresence')
  const scope = effectScope()
  const message = ref('1')
  const typing = scope.run(() => useVisitorTyping('12', () => message.value))!
  const signal = (id: string) => FakeSource.all[0]!.send({ kind: 'typing', id })
  signal('13:1')
  expect(typing.value).toBe(false)
  signal('12:1')
  expect(typing.value).toBe(true)
  signal('12:0')
  expect(typing.value).toBe(false)
  signal('12:1')
  vi.advanceTimersByTime(7999)
  expect(typing.value).toBe(true)
  vi.advanceTimersByTime(1)
  expect(typing.value).toBe(false)
  signal('12:1')
  message.value = '2'
  await nextTick()
  expect(typing.value).toBe(false)
  scope.stop()
})
