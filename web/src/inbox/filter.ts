import type { LocationQuery } from 'vue-router'
import type { Schemas } from '../api/client'

/** What a view shows. It is in the address, so a view is only a link. */
export type Filter = Omit<Schemas['InboxViewChange'], 'name'> & { mentioned?: boolean; tag?: string }
export const states = ['open', 'snoozed', 'closed'] as const
export const sorts = ['newest', 'waiting', 'due'] as const
export const standard: Filter = { state: 'open', assignee: 'me', team: 'any', sort: 'newest' }

const oneOf = <T extends string>(all: readonly T[], value: unknown, other: T) => (all.includes(value as T) ? (value as T) : other)
const idOr = (words: string[], value: unknown, other: string) => (typeof value === 'string' && (words.includes(value) || /^[1-9]\d{0,17}$/.test(value)) ? value : other)

export const readFilter = (query: LocationQuery): Filter => ({
  ...ticketFilter({
    ticket: (['any', 'customer', 'internal'] as const).find(v => v === query.ticket),
    ticketType: idOr([], query.ticketType, ''),
    ticketState: idOr([], query.ticketState, ''),
  }),
  state: oneOf(states, query.state, standard.state),
  assignee: idOr(['any', 'me', 'none'], query.assignee, standard.assignee),
  team: idOr(['any', 'mine', 'none'], query.team, standard.team),
  sort: oneOf(sorts, query.sort, standard.sort),
  ...(query.mentioned === 'true' && { mentioned: true }),
  ...(typeof query.tag === 'string' && /^[1-9]\d{0,17}$/.test(query.tag) && { tag: query.tag }),
})
/** The query of an address, without what is standard. */
export const writeFilter = (f: Filter) => Object.fromEntries((Object.keys({ ...standard, ...f }) as (keyof Filter)[]).filter((k) => f[k] !== standard[k]).map((k) => [k, String(f[k])]))
export const sameFilter = (a: Filter, b: Filter) => a.ticket === b.ticket && a.ticketType === b.ticketType && a.ticketState === b.ticketState
  && !a.mentioned === !b.mentioned && (a.tag ?? '') === (b.tag ?? '') && (Object.keys(standard) as (keyof Filter)[]).every((k) => a[k] === b[k])

export type TicketFilter = Pick<Filter, 'ticket' | 'ticketType' | 'ticketState'>
export function ticketFilter({ ticket, ticketType, ticketState }: TicketFilter): TicketFilter {
  return { ...(ticket && { ticket }), ...(ticketType && { ticketType }), ...(ticketState && { ticketState }) }
}
