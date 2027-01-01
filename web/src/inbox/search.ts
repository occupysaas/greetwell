import type { LocationQuery } from 'vue-router'
import { readFilter, states, ticketFilter, type TicketFilter, type Filter } from './filter'

/** What someone searches for. It is in the address, as filters are. The days are like 2026-03-01. */
export type Search = TicketFilter & { q: string; state: Filter['state'] | 'any'; assignee: string; team: string; from: string; to: string }
export const everything: Search = { q: '', state: 'any', assignee: 'any', team: 'any', from: '', to: '' }

/** The first moment of a day here, or of one after it. */
export function begins(day: string, later = 0) {
  if (!/^\d{4}-\d\d-\d\d$/.test(day)) return undefined
  const [y, m, d] = day.split('-').map(Number) as [number, number, number]
  const date = new Date(y, m - 1, d)
  if (y < 1970 || date.getMonth() !== m - 1 || date.getDate() !== d) return undefined
  return Math.max(0, new Date(y, m - 1, d + later).getTime() / 1000)
}
const dayOr = (value: unknown) => (typeof value === 'string' && begins(value) !== undefined ? value : '')

/** The search in an address, if there is one. */
export function readSearch(query: LocationQuery): Search | undefined {
  if (typeof query.q !== 'string' || !query.q.trim()) return undefined
  const filter = readFilter(query)
  const { assignee, team } = filter
  return { ...ticketFilter(filter), q: query.q.trim(), state: states.find((s) => s === query.state) ?? 'any', assignee: assignee === query.assignee ? assignee : 'any', team, from: dayOr(query.from), to: dayOr(query.to) }
}
const keys = Object.keys(everything) as (keyof Search)[]
export const writeSearch = (s: Search): Record<string, string> => ({ ...ticketFilter(s), ...Object.fromEntries(keys.filter((k) => s[k] !== everything[k]).map((k) => [k, s[k]])) })
/** What the server gets. The last day is part of it. */
export function askFor({ from, to, ...rest }: Search) {
  const [first, end] = [begins(from), begins(to, 1)]
  return { ...rest, ...(first !== undefined && { from: first }), ...(end !== undefined && { to: end }) }
}
export const isNarrowed = (s: Search) => !!Object.keys(ticketFilter(s)).length || keys.some((k) => k !== 'q' && s[k] !== everything[k])
