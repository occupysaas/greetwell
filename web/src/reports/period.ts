import type { LocationQuery } from 'vue-router'
import { i18n } from '../i18n'

/** What a report is about. It is in the address, so a link shows the same. */
export type Asked = { days: string; from: string; to: string; team: string }
export const spans = ['7', '30', '90'] as const
export const longest = 400

const text = (value: unknown) => (typeof value === 'string' ? value : '')
const pad = (n: number) => String(n).padStart(2, '0')
export const dayOf = (date: Date) => `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`
/** Noon, so that no change of clocks moves it to another day. */
const noon = (day: string) => new Date(`${day}T12:00:00`)
export function addDays(day: string, n: number) {
  const date = noon(day)
  date.setDate(date.getDate() + n)
  return dayOf(date)
}

/** `days` is one of the spans, or empty for days that someone chose. */
export function readAsked(query: LocationQuery, today = dayOf(new Date())): Asked {
  const team = /^(none|[1-9]\d{0,17})$/.test(text(query.team)) ? text(query.team) : 'any'
  if (query.from !== undefined || query.to !== undefined) return { days: '', from: text(query.from), to: text(query.to), team }
  const days = spans.find((n) => n === query.days) ?? '30'
  return { days, from: addDays(today, 1 - Number(days)), to: today, team }
}
export const writeAsked = (a: Asked) => ({ ...(a.days ? a.days !== '30' && { days: a.days } : { from: a.from, to: a.to }), ...(a.team !== 'any' && { team: a.team }) })

/** Whether the server can answer. */
export const makesSense = ({ from, to }: Asked, today = dayOf(new Date())) =>
  [from, to].every((day) => /^\d{4}-\d\d-\d\d$/.test(day)) && from >= '1970-01-01' && from <= to && from <= today && to < addDays(from, longest)

export const showDay = (day: string, style: 'short' | 'long') =>
  new Intl.DateTimeFormat(i18n.global.locale.value, style === 'short' ? { day: 'numeric', month: 'short' } : { dateStyle: 'medium' }).format(noon(day))

/** Puts days together into weeks, for a long period. */
export function toWeeks<T extends { day: string; fromCustomers: number; fromTeam: number; closed: number }>(days: readonly T[]) {
  const weeks: { day: string; fromCustomers: number; fromTeam: number; closed: number }[] = []
  days.forEach((d, n) => {
    if (n % 7 === 0) weeks.push({ day: d.day, fromCustomers: 0, fromTeam: 0, closed: 0 })
    const week = weeks.at(-1)!
    week.fromCustomers += d.fromCustomers
    week.fromTeam += d.fromTeam
    week.closed += d.closed
  })
  return weeks
}

/** Such as "1 hr, 10 min". Office hours don't become days, because such a day has fewer hours. */
export function showLength(seconds: number, office = false) {
  const locale = i18n.global.locale.value
  const unit = (value: number, name: string) => new Intl.NumberFormat(locale, { style: 'unit', unit: name, unitDisplay: 'short' }).format(value)
  if (seconds < 60) return unit(seconds, 'second')
  const minutes = Math.round(seconds / 60), hours = office ? Math.floor(minutes / 60) : Math.floor(minutes / 60) % 24
  const days = office ? 0 : Math.floor(minutes / 1440)
  // The two largest units say enough.
  const parts = days ? [unit(days, 'day'), hours && unit(hours, 'hour')] : [hours && unit(hours, 'hour'), minutes % 60 && unit(minutes % 60, 'minute')]
  return new Intl.ListFormat(locale, { style: 'narrow', type: 'unit' }).format(parts.filter((p) => typeof p === 'string'))
}
