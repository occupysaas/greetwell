import { i18n } from '../i18n'

/** What to call someone: the name, or else how they can be reached. */
export const nameOf = (c: { name?: string | null; email?: string | null; phone?: string | null }) => c.name || c.email || c.phone || i18n.global.t('contacts.unnamed')
export const companyName = (c: { name?: string | null; companyId?: string; company_id?: string }) => c.name || c.companyId || c.company_id || ''

/** The first letters of the first and last word, or one letter of an address. */
export function initials(name: string) {
  const words = name.split('@')[0]!.match(/[\p{L}\p{N}]+/gu) ?? []
  const picked = words.length > 1 ? [words[0]!, words.at(-1)!] : words
  return picked.map((w) => [...w][0]!.toLocaleUpperCase()).join('')
}

export const showDate = (seconds: number) => new Intl.DateTimeFormat(i18n.global.locale.value, { dateStyle: 'medium' }).format(seconds * 1000)
export const showTime = (seconds: number) => new Intl.DateTimeFormat(i18n.global.locale.value, { dateStyle: 'medium', timeStyle: 'short' }).format(seconds * 1000)

/** Notes are plain text, but the API has them as HTML with p and br. */
export function noteText(html: string) {
  const page = new DOMParser().parseFromString(html, 'text/html')
  for (const br of page.querySelectorAll('br')) br.replaceWith('\n')
  const paragraphs = [...page.querySelectorAll('p')]
  return paragraphs.length ? paragraphs.map((p) => p.textContent).join('\n\n') : (page.body.textContent ?? '')
}
export const noteHTML = (text: string) => text.replace(/[&<>]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[c]!)

/** The address behind a company's website. Only http and https become links. */
export function webAddress(website: string) {
  const address = /^https?:\/\//i.test(website) ? website : `https://${website}`
  return URL.canParse(address) && /^https?:$/.test(new URL(address).protocol) ? address : undefined
}
