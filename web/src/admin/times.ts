import type { Schemas } from '../api/client'

export type Times = Schemas['ResponseTimes']
/** The same hours on some days of the week. 0 is Sunday. */
export type Span = { days: boolean[]; from: string; to: string }

const clock = (minutes: number) => `${String(Math.floor(minutes / 60) % 24).padStart(2, '0')}:${String(minutes % 60).padStart(2, '0')}`
const minutes = (text: string) => {
  const [hour, minute] = text.split(':').map(Number)
  return hour! * 60 + minute!
}

/** Puts days with the same hours together. */
export function toSpans(hours: Times['hours']): Span[] {
  const spans = new Map<string, Span>()
  for (const { day, from, to } of hours) {
    const key = `${from}-${to}`
    if (!spans.has(key)) spans.set(key, { days: Array(7).fill(false), from: clock(from), to: clock(to) })
    spans.get(key)!.days[day] = true
  }
  return [...spans.values()]
}
/** Midnight as an end is the end of the day. */
export const toHours = (spans: readonly Span[]): Times['hours'] =>
  spans.flatMap(({ days, from, to }) => days.flatMap((on, day) => (on ? [{ day, from: minutes(from), to: minutes(to) || 1440 }] : [])))
export const wrongSpan = ({ from, to }: Span) => !from || !to || (minutes(to) || 1440) <= minutes(from)

export const showLength = (length: number | null) => (length === null ? '' : `${Math.floor(length / 60)}:${String(length % 60).padStart(2, '0')}`)
/** Reads hours and minutes such as 4:30, or whole hours. Nothing is null, and what is wrong undefined. */
export function readLength(text: string) {
  if (!text.trim()) return null
  const found = /^(\d{1,4})(?::([0-5]\d))?$/.exec(text.trim())
  const length = found ? Number(found[1]) * 60 + Number(found[2] ?? 0) : 0
  return length >= 1 && length <= 60_000 ? length : undefined
}

export const targets = [['firstReply', 'first_reply'], ['nextReply', 'next_reply'], ['closing', 'closing']] as const
/** What the form starts with if nothing was set. */
export const usual = (): Times => ({
  zone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
  hours: [1, 2, 3, 4, 5].map((day) => ({ day, from: 540, to: 1020 })), holidays: [], firstReply: null, nextReply: null, closing: null,
})
export const zones = (chosen: string) => [...new Set(['UTC', chosen, ...Intl.supportedValuesOf('timeZone')])].filter(Boolean).sort().map((value) => ({ value, label: value.replaceAll('_', ' ') }))
