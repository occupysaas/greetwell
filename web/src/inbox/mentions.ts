import type { Schemas } from '../api/client'
import { lower } from '../i18n'

export type Colleague = Schemas['Colleague']

/** What is typed after an @ that begins a word, if the cursor is behind it. */
export function asked(text: string, cursor: number) {
  const found = /(?:^|[\s(])@([^\n@]{0,60})$/u.exec(text.slice(0, cursor))
  return found ? { start: cursor - found[1]!.length - 1, query: found[1]! } : undefined
}

/** Those with a word in their name that begins like this. */
export function suggested(all: readonly Colleague[], query: string) {
  const start = lower(query)
  return all.filter((c) => lower(c.name).startsWith(start) || lower(c.name).split(/\s+/).some((word) => word.startsWith(start))).slice(0, 8)
}

/** Whose name still stands in the text. A longer name counts before a shorter one in it,
 * and of two people with one name the one who was chosen last. */
export function stillNamed(text: string, chosen: readonly Colleague[]) {
  const kept: Colleague[] = []
  const names = [...new Set(chosen.map((c) => c.name))].sort((a, b) => b.length - a.length)
  for (const name of names) {
    const parts = text.split(`@${name}`)
    text = parts.join('\n')
    const times = parts.length - 1
    const same = new Map(chosen.filter((c) => c.name === name).map((c) => [c.id, c]))
    if (times) kept.push(...[...same.values()].slice(-times))
  }
  return kept
}

/** Puts a text where the cursor is, as if it was typed. */
export function insertAt(area: HTMLTextAreaElement, text: string, start = area.selectionStart, end = area.selectionEnd) {
  area.setRangeText(text, start, end, 'end')
  area.dispatchEvent(new Event('input', { bubbles: true }))
}
