// @vitest-environment happy-dom
import { afterEach, expect, it, vi } from 'vitest'
import { rich } from '../src/rich'

afterEach(() => { vi.restoreAllMocks() })

it('rebuilds only allowed formatting and turns headings into paragraphs', () => {
  const insert = vi.spyOn(Element.prototype, 'innerHTML', 'set')
  const tags = 'P B I U S CODE PRE BLOCKQUOTE UL OL LI BR HR'.split(' ')
  const html = tags.map(tag => '<' + tag + ' style="color:red">').join('')
  const result = rich(html + '<h6>Title</h6><img src=x><script>bad()</script><svg onload="bad()"></svg>', '')
  expect([...result.querySelectorAll('*')].map(el => el.tagName)).toEqual([...tags, 'P'])
  expect(result.querySelector('[style],[onload]')).toBeNull()
  expect(result.textContent).toBe('Title')
  expect(insert).not.toHaveBeenCalled()
})

it('opens only explicit safe schemes in isolated tabs', () => {
  const urls = ['http://a.test', 'https://b.test', 'mailto:a@b.test', 'tel:123', '/x', 'javascript:bad()', 'data:,x']
  const result = rich(urls.map(url => '<a onclick="x" href="' + url + '">x</a>').join(''), '')
  expect([...result.querySelectorAll('a')].map(a => [a.protocol, a.target, a.rel, a.hasAttribute('onclick')]))
    .toEqual(['http:', 'https:', 'mailto:', 'tel:'].map(s => [s, '_blank', 'noopener noreferrer', false]))
  expect(result.textContent).toBe('xxxxxxx')
})

it('falls back to literal text when Trusted Types forbids parsing', () => {
  vi.spyOn(DOMParser.prototype, 'parseFromString').mockImplementation(() => { throw TypeError() })
  const result = rich('<p>x</p>', '<b>x</b>')
  expect(result.textContent).toBe('<b>x</b>')
  expect(result.children.length).toBe(0)
})
