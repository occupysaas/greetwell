// ProseMirror schema for Help Center articles, aligned strictly with Greetwell's
// internal/richtext allowlist (p, h1-h3, ul, ol, li, blockquote, pre, hr, br, b, i, u, s, code, a).
// Adapted from occupysaas/sophidora web/src/richtext/schema.ts (commit 5d10fd8fdd514fe9d8769a08bf2c52fdb221ac44, Apache-2.0).
import { DOMParser, DOMSerializer, Schema, type Node as PMNode } from 'prosemirror-model'

/** Only safe link protocols are accepted inside the editor and serialized HTML. */
export function isSafeLink(raw: string): string {
  const trimmed = raw.trim()
  if (!trimmed) return ''
  try {
    const u = new URL(trimmed)
    if (u.protocol === 'http:' || u.protocol === 'https:') return u.host ? u.toString() : ''
    if (u.protocol === 'mailto:' || u.protocol === 'tel:') return u.pathname ? u.toString() : ''
  } catch {
    return ''
  }
  return ''
}

export const articleSchema = new Schema({
  nodes: {
    doc: { content: 'block+' },
    paragraph: {
      group: 'block',
      content: 'inline*',
      parseDOM: [{ tag: 'p' }],
      toDOM: () => ['p', { dir: 'auto' }, 0],
    },
    heading: {
      group: 'block',
      content: 'inline*',
      defining: true,
      attrs: { level: { default: 2 } },
      parseDOM: [1, 2, 3, 4, 5, 6].map((level) => ({
        tag: `h${level}`,
        getAttrs: () => ({ level: Math.min(3, Math.max(1, level)) }),
      })),
      toDOM: (node) => [`h${Math.min(3, Math.max(1, Number(node.attrs.level) || 2))}`, { dir: 'auto' }, 0],
    },
    bulletList: {
      group: 'block',
      content: 'listItem+',
      parseDOM: [{ tag: 'ul' }],
      toDOM: () => ['ul', 0],
    },
    orderedList: {
      group: 'block',
      content: 'listItem+',
      parseDOM: [{ tag: 'ol' }],
      toDOM: () => ['ol', 0],
    },
    listItem: {
      content: 'block+',
      defining: true,
      parseDOM: [{ tag: 'li' }],
      toDOM: () => ['li', 0],
    },
    blockquote: {
      group: 'block',
      content: 'block+',
      defining: true,
      parseDOM: [{ tag: 'blockquote' }],
      toDOM: () => ['blockquote', 0],
    },
    codeBlock: {
      group: 'block',
      content: 'text*',
      marks: '',
      code: true,
      defining: true,
      parseDOM: [{ tag: 'pre', preserveWhitespace: 'full' }],
      toDOM: () => ['pre', { dir: 'ltr' }, ['code', 0]],
    },
    horizontalRule: {
      group: 'block',
      parseDOM: [{ tag: 'hr' }],
      toDOM: () => ['hr'],
    },
    hardBreak: {
      inline: true,
      group: 'inline',
      selectable: false,
      parseDOM: [{ tag: 'br' }],
      toDOM: () => ['br'],
    },
    text: { group: 'inline' },
  },
  marks: {
    strong: {
      parseDOM: [{ tag: 'strong' }, { tag: 'b' }],
      toDOM: () => ['b', 0],
    },
    em: {
      parseDOM: [{ tag: 'em' }, { tag: 'i' }],
      toDOM: () => ['i', 0],
    },
    underline: {
      parseDOM: [{ tag: 'u' }],
      toDOM: () => ['u', 0],
    },
    strike: {
      parseDOM: [{ tag: 's' }, { tag: 'del' }, { tag: 'strike' }],
      toDOM: () => ['s', 0],
    },
    code: {
      parseDOM: [{ tag: 'code' }],
      toDOM: () => ['code', 0],
    },
    link: {
      attrs: { href: {} },
      inclusive: false,
      parseDOM: [
        {
          tag: 'a[href]',
          getAttrs: (dom) => {
            const safe = isSafeLink((dom as HTMLElement).getAttribute('href') ?? '')
            return safe ? { href: safe } : false
          },
        },
      ],
      toDOM: (mark) => ['a', { href: String(mark.attrs.href) }, 0],
    },
  },
})

const parser = DOMParser.fromSchema(articleSchema)
const serializer = DOMSerializer.fromSchema(articleSchema)

/** Parses sanitized HTML into a ProseMirror document. */
export function htmlToDoc(html: string): PMNode {
  const container = document.createElement('div')
  // Parse safely using DOMParser so scripts/event handlers never execute while editing.
  const parsed = new window.DOMParser().parseFromString(html || '<p></p>', 'text/html')
  for (const child of [...parsed.body.childNodes]) {
    container.append(document.importNode(child, true))
  }
  return parser.parse(container)
}

/** Serializes a ProseMirror document to clean HTML matching internal/richtext. */
export function docToHtml(doc: PMNode): string {
  const container = document.createElement('div')
  container.append(serializer.serializeFragment(doc.content))
  const text = container.textContent?.trim() ?? ''
  if (!text && !container.querySelector('hr')) return ''
  return container.innerHTML
}
