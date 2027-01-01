import { i18n } from '../i18n'
import type { Schemas } from '../api/client'

export type Notice = Schemas['Notification']

/** Says who and what, as the emails do. It never has what someone wrote. */
export function noticeText(n: Notice) {
  const { t } = i18n.global
  const values = { customer: n.customer ?? t('contacts.unnamed'), name: n.by ?? '', count: n.count }
  return n.kind === 'assignment' && !n.by ? t('notice.given', values) : t(`notice.${n.kind}`, values, n.count)
}
export const noticeLink = (n: Notice) =>
  n.kind === 'flood' ? { path: '/team', query: { tab: 'widget' } } : { path: '/inbox', query: { assignee: 'any', conversation: n.conversation } }
