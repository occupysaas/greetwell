import { expect, it } from 'vitest'
import { mount } from '../pages/mountForTest'
import MessageText from './MessageText'
import { asked, stillNamed, suggested } from './mentions'
import { placeholder } from '../replies/fields'
import { askFor, isNarrowed, readSearch, writeSearch } from './search'
import { readFilter, sameFilter, standard, writeFilter } from './filter'

const shown = (html: string) => mount(MessageText, { html }).firstElementChild!.innerHTML

it('shows the tags of messages', () => {
  expect(shown('<p>Hi <b>there</b><br>you</p><ul><li>One</li></ul>')).toBe('<p>Hi <b>there</b><br>you</p><ul class="list-disc ps-6"><li>One</li></ul>')
  expect(shown('<h1>Big</h1>')).toBe('<p class="font-bold">Big</p>')
  expect(shown('<a href="https://example.com/x">x</a>')).toContain('rel="noopener noreferrer"')
})

it('never lets anything else through, whatever the server sent', () => {
  for (const html of ['<img src=x onerror=alert(1)>', '<script>alert(1)</script>', '<p onclick="alert(1)" style="position:fixed">x</p>', '<a href="javascript:alert(1)">x</a>',
    '<svg onload=alert(1)><a href="https://example.com">x</a></svg>', '<iframe srcdoc="x"></iframe>', '<form action="/x"><input name=y><button>z</button></form>', '<a href=" javascript:alert(1)">x</a>', '<constructor>x</constructor>']) {
    expect(shown(html), html).not.toMatch(/<(img|script|svg|iframe|form|input|button|constructor)|on\w+=|javascript:|style=/i)
  }
})

it('keeps a view in the address, and ignores what is wrong there', () => {
  expect(readFilter({})).toEqual(standard)
  expect(writeFilter(standard)).toEqual({})
  const other = { state: 'closed', assignee: '12', team: 'mine', sort: 'waiting' } as const
  expect(sameFilter(readFilter(writeFilter(other)), other)).toBe(true)
  expect(readFilter(writeFilter({ ...other, mentioned: true }))).toEqual({ ...other, mentioned: true })
  expect(sameFilter({ ...other, mentioned: true }, other)).toBe(false)
  expect(readFilter({ state: 'lost', assignee: '-1', team: ['1', '2'], sort: null })).toEqual(standard)
})

const [mei, tanaka, twin, jonas] = [{ id: '1', name: 'Mei' }, { id: '2', name: 'Mei Tanaka' }, { id: '3', name: 'Mei Tanaka' }, { id: '4', name: 'Jonas Weber' }].map((c) => ({ ...c, email: '' })) as [never, never, never, never]
it('suggests colleagues after an @ that begins a word', () => {
  expect(asked('Hi @Mei Ta', 10)).toEqual({ start: 3, query: 'Mei Ta' })
  expect(asked('@', 1)).toEqual({ start: 0, query: '' })
  expect(asked('Hi @Mei and', 5)).toEqual({ start: 3, query: 'M' })
  for (const text of ['mei@example', 'Hi', '@Mei\nx']) expect(asked(text, text.length), text).toBeUndefined()
  expect(suggested([mei, tanaka, jonas], 'we')).toEqual([jonas])
  expect(suggested([mei, tanaka, jonas], 'mei t')).toEqual([tanaka])
})

it('mentions only those whose name still stands in the text', () => {
  expect(stillNamed('@Mei Tanaka look', [mei, tanaka])).toEqual([tanaka])
  expect(stillNamed('@Mei and @Mei Tanaka', [mei, tanaka])).toEqual([tanaka, mei])
  expect(stillNamed('@Mei Tanaka look', [tanaka, twin])).toEqual([twin])
  expect(stillNamed('Jonas Weber', [jonas])).toEqual([])
})

it('shows mentioned names in bold, and nothing else', () => {
  const html = mount(MessageText, { html: '<p>@Mei Tanaka and @Mei, not @Jonas &lt;b&gt;</p>', names: ['Mei', 'Mei Tanaka'] }).querySelector('p')!.innerHTML
  expect(html.replace(/ data-mention=""/g, '')).toBe('<b>@Mei Tanaka</b> and <b>@Mei</b>, not @Jonas &lt;b&gt;')
})

it('writes fields that the server can read', () => {
  expect(placeholder('user.name', ' "you" }} ')).toBe('{{user.name|fallback:"\'you\'"}}')
  expect(placeholder('user.name', '')).toBe('{{user.name}}')
  expect(placeholder('teammate.name', 'x')).toBe('{{teammate.name}}')
})

it('keeps a search in the address', () => {
  expect(readSearch({})).toBeUndefined()
  expect(readSearch({ q: '  ' })).toBeUndefined()
  expect(readSearch({ q: ['a', 'b'] })).toBeUndefined()
  const plain = { q: 'late refund', state: 'any', assignee: 'any', team: 'any', from: '', to: '' } as const
  expect(readSearch({ q: ' late refund ' })).toEqual(plain)
  expect(writeSearch(plain)).toEqual({ q: 'late refund' })
  expect(isNarrowed(plain)).toBe(false)
  const narrow = { ...plain, state: 'closed', assignee: 'me', team: '4', from: '2026-02-27', to: '2026-02-28' } as const
  expect(readSearch(writeSearch(narrow))).toEqual(narrow)
  expect(isNarrowed(narrow)).toBe(true)
  expect(readSearch({ q: 'x', state: 'lost', assignee: '-1', team: 'x', from: '2026-02-30', to: 'now' })).toEqual({ ...plain, q: 'x' })
})

it('searches whole days', () => {
  const day = { q: 'x', state: 'any', assignee: 'any', team: 'any', from: '2026-02-28', to: '2026-02-28' } as const
  expect(askFor(day)).toEqual({ q: 'x', state: 'any', assignee: 'any', team: 'any', from: new Date(2026, 1, 28).getTime() / 1000, to: new Date(2026, 2, 1).getTime() / 1000 })
  expect(askFor({ ...day, from: '', to: '' })).toEqual({ q: 'x', state: 'any', assignee: 'any', team: 'any' })
})
