const allowed = new Set('P B I U S CODE PRE BLOCKQUOTE UL OL LI BR HR'.split(' '))

export function rich(html: string, text: string): DocumentFragment {
  const result = document.createDocumentFragment()
  function copy(source: Node, parent: Node) {
    if (source.nodeType === Node.TEXT_NODE) {
      parent.appendChild(document.createTextNode(source.textContent ?? ''))
      return
    }
    if (source.nodeType !== Node.ELEMENT_NODE) return
    const element = source as Element
    const tag = /^H[1-6]$/.test(element.tagName) ? 'P' : element.tagName
    if (['SCRIPT', 'STYLE', 'SVG', 'IFRAME', 'OBJECT'].includes(tag.toUpperCase())) return
    if (allowed.has(tag)) parent = parent.appendChild(document.createElement(tag))
    if (tag === 'A') {
      const href = element.getAttribute('href') ?? ''
      if (/^(https?|mailto|tel):/i.test(href)) {
        const a = document.createElement('a')
        a.href = href
        a.target = '_blank'
        a.rel = 'noopener noreferrer'
        parent = parent.appendChild(a)
      }
    }
    for (const child of source.childNodes) copy(child, parent)
  }

  try {
    const body = new DOMParser().parseFromString(html, 'text/html').body
    for (const child of body.childNodes) copy(child, result)
  } catch {
    // The host page may require TrustedHTML even for an inert document.
    result.textContent = text
  }
  return result
}
