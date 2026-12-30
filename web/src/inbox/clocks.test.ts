import { expect, it } from 'vitest'
import { clockText, dueText, firstDue, isLate, type Clock } from './clocks'

const now = new Date(2026, 2, 6, 12).getTime() / 1000
const clock = (more: Partial<Clock>): Clock => ({ kind: 'first_reply', dueAt: now + 2400, missed: false, paused: false, opensAt: null, result: null, ...more })

it('says when an answer is due', () => {
  expect(dueText(clock({}), now)).toBe('Reply due in 40 minutes')
  expect(dueText(clock({ dueAt: now + 20 }), now)).toBe('Reply due in 1 minute')
  expect(dueText(clock({ dueAt: now + 7200 }), now)).toMatch(/^Reply due 2:00\sPM$/)
  expect(dueText(clock({ dueAt: now + 86_400 }), now)).toContain('Mar 7, 2026')
  expect(dueText(clock({ kind: 'closing' }), now)).toBe('Closing due in 40 minutes')
})

it('notices that a target is missed without asking the server', () => {
  expect(isLate(clock({}), now)).toBe(false)
  expect(isLate(clock({}), now + 2401)).toBe(true)
  expect(dueText(clock({}), now + 2401)).toMatch(/^Reply was due 12:40/)
})

it('says why a clock is paused', () => {
  const paused = clock({ kind: 'closing', dueAt: null, paused: true })
  expect(clockText(paused, 'open', now)).toBe('paused until the customer writes')
  expect(clockText(paused, 'snoozed', now)).toBe('paused while snoozed')
  expect(clockText(clock({ dueAt: now + 90_000, opensAt: now + 80_000 }), 'open', now)).toContain('outside office hours')
  expect(clockText(clock({ dueAt: null, result: 'met' }), 'open', now)).toBe('in time')
})

it('picks what is due first', () => {
  expect(firstDue([clock({ dueAt: null }), clock({ dueAt: 9 }), clock({ dueAt: 5 })])?.dueAt).toBe(5)
  expect(firstDue([clock({ dueAt: null })])).toBeUndefined()
})
