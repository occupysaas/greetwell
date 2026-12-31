import { afterEach, describe, expect, it } from 'vitest'
import { i18n } from '../i18n'
import { addDays, makesSense, readAsked, showLength, toWeeks, writeAsked } from './period'

const today = '2027-03-29'
describe('a period', () => {
  it('ends today, and is in the address', () => {
    expect(readAsked({}, today)).toEqual({ days: '30', from: '2027-02-28', to: today, team: 'any' })
    expect(readAsked({ days: '7', team: '12' }, today)).toEqual({ days: '7', from: '2027-03-23', to: today, team: '12' })
    expect(readAsked({ days: '8', team: 'x' }, today)).toMatchObject({ days: '30', team: 'any' })
    const own = { from: '2027-01-01', to: '2027-01-31', team: 'none' }
    expect(writeAsked(readAsked(own, today))).toEqual(own)
    expect(writeAsked(readAsked({ days: '90' }, today))).toEqual({ days: '90' })
    expect(writeAsked(readAsked({}, today))).toEqual({})
  })
  it('has at most 400 days', () => {
    const sense = (from: string, to: string) => makesSense({ days: '', from, to, team: 'any' }, today)
    expect(sense('2026-01-01', '2027-02-04')).toBe(true)
    expect(sense('2026-01-01', '2027-02-05')).toBe(false)
    expect(sense('2027-01-02', '2027-01-01')).toBe(false)
    expect(sense('', '2027-01-01')).toBe(false)
    expect(sense('2027-03-30', '2027-03-31')).toBe(false)
  })
  it('counts days over a change of clocks', () => expect(addDays('2027-03-27', 2)).toBe(today))
})

it('puts days together into weeks', () => {
  const days = Array.from({ length: 9 }, (_, n) => ({ day: addDays('2027-01-01', n), fromCustomers: 1, fromTeam: 0, closed: n }))
  expect(toWeeks(days)).toEqual([{ day: '2027-01-01', fromCustomers: 7, fromTeam: 0, closed: 21 }, { day: '2027-01-08', fromCustomers: 2, fromTeam: 0, closed: 15 }])
})

describe('a length', () => {
  afterEach(() => (i18n.global.locale.value = 'en'))
  it('has the two largest units', () => {
    expect([0, 59, 60, 3600, 4200, 90_000, 86_400].map((s) => showLength(s))).toEqual(['0 sec', '59 sec', '1 min', '1 hr', '1 hr 10 min', '1 day 1 hr', '1 day'])
  })
  it('keeps office hours as hours', () => expect(showLength(90_000, true)).toBe('25 hr'))
  it('is in the language of the reader', () => {
    i18n.global.locale.value = 'de'
    expect(showLength(4200)).toBe('1 Std., 10 Min.')
  })
})
