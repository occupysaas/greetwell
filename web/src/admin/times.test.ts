import { expect, it } from 'vitest'
import { readLength, showLength, toHours, toSpans, usual, wrongSpan } from './times'

it('puts days with the same hours together, and takes them apart again', () => {
  const spans = toSpans(usual().hours)
  expect(spans).toEqual([{ days: [false, true, true, true, true, true, false], from: '09:00', to: '17:00' }])
  expect(toHours(spans)).toEqual(usual().hours)
  const night = [{ day: 0, from: 0, to: 1440 }, { day: 1, from: 540, to: 720 }, { day: 1, from: 780, to: 1020 }]
  expect(toSpans(night)[0]).toMatchObject({ from: '00:00', to: '00:00' })
  expect(toHours(toSpans(night))).toEqual(night)
})

it('knows which hours are wrong', () => {
  const days = Array(7).fill(true)
  for (const [from, to, wrong] of [['09:00', '17:00', false], ['09:00', '00:00', false], ['17:00', '09:00', true], ['09:00', '09:00', true], ['', '09:00', true], ['09:00', '', true]] as const) expect(wrongSpan({ days, from, to }), `${from}-${to}`).toBe(wrong)
})

it('reads and shows how long something may take', () => {
  for (const [text, length] of [['', null], [' 4:30 ', 270], ['4', 240], ['0:01', 1], ['1000:00', 60_000], ['1000:01', undefined], ['0:00', undefined], ['4:60', undefined], ['x', undefined], ['-1', undefined], ['4.5', undefined]] as const) expect(readLength(text), text).toBe(length)
  expect([showLength(null), showLength(270), showLength(5)]).toEqual(['', '4:30', '0:05'])
})
