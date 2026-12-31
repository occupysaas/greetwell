// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { docToHtml, htmlToDoc, isSafeLink } from './editorSchema'

describe('Help article ProseMirror schema', () => {
  it('strips unsafe tags and javascript: links while keeping safe formatting', () => {
    const dirty = '<h2>Setup</h2><script>alert(1)</script><p><b>Bold</b> and <a href="javascript:alert(2)">bad</a> and <a href="https://example.com/docs">docs</a></p>'
    const doc = htmlToDoc(dirty)
    const html = docToHtml(doc)
    expect(html).not.toContain('script')
    expect(html).not.toContain('javascript:')
    expect(html).toContain('<h2 dir="auto">Setup</h2>')
    expect(html).toContain('<b>Bold</b>')
    expect(html).toContain('href="https://example.com/docs"')
  })

  it('validates safe link protocols', () => {
    expect(isSafeLink('https://example.com/help')).toBe('https://example.com/help')
    expect(isSafeLink('mailto:support@example.com')).toBe('mailto:support@example.com')
    expect(isSafeLink('javascript:alert(1)')).toBe('')
    expect(isSafeLink('data:text/html,hi')).toBe('')
  })
})
