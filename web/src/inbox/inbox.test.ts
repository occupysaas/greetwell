import { expect, it } from 'vitest'
import { mount } from '../pages/mountForTest'
import MessageText from './MessageText'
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
  expect(readFilter({ state: 'lost', assignee: '-1', team: ['1', '2'], sort: null })).toEqual(standard)
})
