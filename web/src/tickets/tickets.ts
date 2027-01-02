import { inject, provide, shallowRef, type InjectionKey } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../contacts/text'

export type Settings = Schemas['TicketSettings']
export type Ticket = Schemas['DeskTicket']
export type Field = Schemas['TicketField']
type State = Schemas['DeskTicketState']
export const customerKeys = {
  submitted: 'export.ticketSubmitted', in_progress: 'export.ticketInProgress',
  waiting_on_customer: 'export.ticketWaiting', resolved: 'export.ticketResolved',
}
export function useStateNames() {
  const { t } = useI18n()
  return {
    team: (state: State) => state.name ?? t(`tickets.${state.category}`),
    customer: (state: State) => state.customerName ?? t(customerKeys[state.category]),
  }
}

type Summary = Pick<Ticket, 'type' | 'state'>
const key: InjectionKey<ReturnType<typeof definitions>> = Symbol('ticket settings')
function definitions() {
  const settings = shallowRef<Settings>({ types: [], states: [] })
  let pending: Promise<void> | undefined
  const tried = new Set<string>()
  function load() {
    pending ??= api.GET('/api/greetwell/1/ticket-types').then(({ data }) => {
      if (data?.types) settings.value = data
    }).catch(() => {}).finally(() => { pending = undefined })
    return pending
  }
  async function check(rows: (Summary | undefined | null)[]) {
    await pending
    // Remember misses across live refreshes, even if a definition never arrives.
    const missing = new Set<string>()
    for (const row of rows) {
      if (!row) continue
      if (!settings.value.types.some(t => t.id === row.type)) missing.add('type-' + row.type)
      if (!settings.value.states.some(s => s.id === row.state)) missing.add('state-' + row.state)
    }
    if (![...missing].some(id => !tried.has(id))) return
    for (const id of missing) tried.add(id)
    await load()
  }
  return { settings, load, check }
}

function useDefinitions(enabled = true) {
  const inherited = inject(key, null)
  if (inherited) return inherited
  const shared = definitions()
  provide(key, shared)
  if (enabled) void shared.load()
  return shared
}

export const useTickets = (enabled = true) => useDefinitions(enabled).settings

/** Reads the definitions again after a refused save, where a page has any. */
export const useReload = () => inject(key, null)?.load ?? (() => Promise.resolve())

export const internal = (ticket: Schemas['InboxItem']['ticket']) => !!ticket && ticket.category !== 'Customer'
export function useTicketText() {
  const { t } = useI18n()
  const { team } = useStateNames()
  const { settings, check, load } = useDefinitions()
  const type = (id: string) => settings.value.types.find(row => row.id === id)
  function state(id: string | null) {
    const found = settings.value.states.find(row => row.id === id)
    return found ? team(found) : '—'
  }
  function summary(ticket: Schemas['InboxTicket']) {
    return [internal(ticket) && t('tickets.internal'), type(ticket.type)?.name, '#' + ticket.number, state(ticket.state), ticket.title].filter(Boolean).join(' · ')
  }
  const label = useFieldLabel()
  const value = useFieldValue()
  return { settings, check, load, type, state, summary, label, value }
}

export function useFieldValue() {
  const { t } = useI18n()
  return function value(field: Field | undefined, raw: Ticket['fields'][string] | undefined) {
    if (raw == null) return '—'
    if (typeof raw === 'boolean') return t(raw ? 'contacts.yes' : 'c2.no')
    if (field?.kind === 'datetime') return showTime(Number(raw))
    return field?.items.find(item => item.id === raw)?.text ?? String(raw)
  }
}

export function useFieldLabel() {
  const { t } = useI18n()
  return (name: string) => name === '_default_title_' ? t('help.articleTitle') : name === '_default_description_' ? t('c2.description') : name
}

export function stored(ticket: Ticket | undefined, field: Field) {
  return ticket && Object.hasOwn(ticket.fields, field.name) ? ticket.fields[field.name] : undefined
}

export function inputValue(field: Field, value: Ticket['fields'][string] | undefined) {
  if (value == null) return ''
  if (field.kind !== 'datetime') return String(value)
  const date = new Date(Number(value) * 1000)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 19)
}

export function fieldValue(field: Field, text: string) {
  if (!text) return null
  switch (field.kind) {
    case 'boolean': return text === 'true'
    case 'integer': return /^-?\d+$/.test(text.trim()) && Number.isSafeInteger(Number(text)) ? Number(text) : NaN
    case 'decimal': return /^-?\d+(\.\d+)?$/.test(text.trim()) ? Number(text) : NaN
    case 'datetime': return new Date(text).getTime() / 1000
    default: return text
  }
}
