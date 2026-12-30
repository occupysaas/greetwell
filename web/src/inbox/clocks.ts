import { onScopeDispose, ref } from 'vue'
import type { Schemas } from '../api/client'
import { i18n } from '../i18n'
import { showTime } from '../contacts/text'

export type Clock = Schemas['ResponseClock']

/** The time in seconds, new every quarter of a minute, so that "in 5 minutes" stays true. */
export function useNow() {
  const now = ref(Date.now() / 1000)
  const timer = setInterval(() => (now.value = Date.now() / 1000), 15_000)
  onScopeDispose(() => clearInterval(timer))
  return now
}

const day = (seconds: number) => new Date(seconds * 1000).toDateString()
const when = (seconds: number, now: number) =>
  day(seconds) === day(now) ? new Intl.DateTimeFormat(i18n.global.locale.value, { timeStyle: 'short' }).format(seconds * 1000) : showTime(seconds)
export const isLate = (c: Clock, now: number) => !c.result && (c.missed || (c.dueAt !== null && c.dueAt < now))

/** What is due first in a conversation, if anything is. */
export const firstDue = (clocks: readonly Clock[]) => clocks.filter((c) => c.dueAt !== null).sort((a, b) => a.dueAt! - b.dueAt!)[0]

/** Such as "Reply due in 5 minutes", for a clock with a time. */
export function dueText(c: Clock, now: number) {
  const { t } = i18n.global
  const what = c.kind === 'closing' ? 'closing' : 'reply'
  const minutes = Math.max(1, Math.ceil((c.dueAt! - now) / 60))
  if (isLate(c, now)) return t(`due.${what}Was`, { time: when(c.dueAt!, now) })
  return minutes <= 60 ? t(`due.${what}Minutes`, { count: minutes }, minutes) : t(`due.${what}At`, { time: when(c.dueAt!, now) })
}
/** How a clock is, and if it is paused, why. */
export function clockText(c: Clock, state: string, now: number) {
  const { t } = i18n.global
  if (c.result) return t(`clocks.${c.result}`)
  if (c.paused) return t(state === 'snoozed' ? 'clocks.snoozed' : 'clocks.waiting')
  if (c.dueAt === null) return ''
  const due = dueText(c, now)
  return c.opensAt && c.opensAt > now && !isLate(c, now) ? `${due} (${t('clocks.hours', { time: when(c.opensAt, now) })})` : due
}
