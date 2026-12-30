import { expect, it } from 'vitest'
import { initials, nameOf, noteHTML, noteText, webAddress } from './text'

it('names people by what is known', () => {
  expect(nameOf({ name: 'Rosa', email: 'rosa@example.com' })).toBe('Rosa')
  expect(nameOf({ name: null, email: 'rosa@example.com' })).toBe('rosa@example.com')
  expect(nameOf({ email: '' })).toBe('No name')
  expect(['Rosa Maria Almeida', 'noa', 'visitor@example.com', '田中 美', '***'].map(initials)).toEqual(['RA', 'N', 'V', '田美', ''])
})

it('keeps notes as they were typed', () => {
  expect(noteText('<p>a &lt;b&gt; &amp; c</p><p>d<br>e</p>')).toBe('a <b> & c\n\nd\ne')
  expect(noteText('<p><img src=x onerror=alert(1)>x</p>')).toBe('x')
  expect(noteHTML('a <b> & c')).toBe('a &lt;b&gt; &amp; c')
})

it('only links to web addresses', () => {
  expect(webAddress('https://hill.example/a')).toBe('https://hill.example/a')
  expect(webAddress('hill.example')).toBe('https://hill.example')
  expect(webAddress('javascript:alert(1)')).toBeUndefined()
})
