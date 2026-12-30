import { h, type FunctionalComponent, type VNodeChild } from 'vue'

// Shows the text of a message. The server let only a few tags through. They are built
// again here from the same list, so whatever a visitor wrote never becomes HTML.
const kept: Record<string, string> = {
  P: '', B: '', I: '', U: '', S: '', BR: '', LI: '', HR: 'my-2 border-hair', UL: 'list-disc ps-6', OL: 'list-decimal ps-6',
  BLOCKQUOTE: 'border-s-4 border-hair ps-3', PRE: 'whitespace-pre-wrap font-mono', CODE: 'font-mono',
}
const empty = new Set(['BR', 'HR'])

/** Text with the names of mentioned people in bold. */
function withNames(text: string, names: string[]): VNodeChild {
  const name = names.map((n) => `@${n}`).filter((n) => text.includes(n)).sort((a, b) => text.indexOf(a) - text.indexOf(b) || b.length - a.length)[0]
  if (!name) return text
  const at = text.indexOf(name)
  return [text.slice(0, at), h('b', { 'data-mention': '' }, name), withNames(text.slice(at + name.length), names)]
}

function build(node: Node, names: string[]): VNodeChild {
  if (node.nodeType === Node.TEXT_NODE) return withNames(node.textContent ?? '', names)
  if (!(node instanceof Element)) return
  const inside = () => [...node.childNodes].map((child) => build(child, names))
  const name = node.tagName
  if (name === 'A') {
    const href = node.getAttribute('href') ?? ''
    return /^(https?:\/\/|mailto:|tel:)/i.test(href) ? h('a', { href, target: '_blank', rel: 'noopener noreferrer', class: 'underline' }, inside()) : inside()
  }
  // The headings of a message aren't those of the page.
  if (/^H[1-3]$/.test(name)) return h('p', { class: 'font-bold' }, inside())
  if (!Object.hasOwn(kept, name)) return inside()
  return h(name.toLowerCase(), { class: kept[name] || undefined }, empty.has(name) ? undefined : inside())
}

const MessageText: FunctionalComponent<{ html: string; names?: string[] }> = ({ html, names = [] }) =>
  h('div', { dir: 'auto', class: 'grid gap-2 wrap-anywhere' }, [...new DOMParser().parseFromString(html, 'text/html').body.childNodes].map((node) => build(node, names)))
MessageText.props = ['html', 'names']
export default MessageText
