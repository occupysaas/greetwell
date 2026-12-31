// ProseMirror commands, Markdown input rules, and keymap for Help Center articles.
// Adapted from occupysaas/sophidora web/src/richtext/commands.ts (commit 5d10fd8fdd514fe9d8769a08bf2c52fdb221ac44, Apache-2.0).
import { baseKeymap, exitCode, setBlockType, toggleMark, wrapIn } from 'prosemirror-commands'
import { history, redo, undo } from 'prosemirror-history'
import { InputRule, inputRules, textblockTypeInputRule, undoInputRule, wrappingInputRule } from 'prosemirror-inputrules'
import { keymap } from 'prosemirror-keymap'
import { Fragment, type MarkType, type NodeType } from 'prosemirror-model'
import { liftListItem, sinkListItem, splitListItem, wrapInList } from 'prosemirror-schema-list'
import { TextSelection, type Command, type EditorState } from 'prosemirror-state'
import { liftTarget } from 'prosemirror-transform'
import { articleSchema, isSafeLink } from './editorSchema'

const { nodes: n, marks: m } = articleSchema
const lists = [n.bulletList!, n.orderedList!]

export { redo, undo }

export function around(state: EditorState, ...types: NodeType[]) {
  const { $from } = state.selection
  for (let depth = $from.depth; depth > 0; depth--) {
    if (types.includes($from.node(depth).type)) return { node: $from.node(depth), pos: $from.before(depth), depth }
  }
}

export const currentList = (state: EditorState) => around(state, ...lists)?.node.type
export const inCode = (state: EditorState) => !!state.selection.$from.parent.type.spec.code
export const indent: Command = sinkListItem(n.listItem!)
export const outdent: Command = liftListItem(n.listItem!)

export function hasMark(state: EditorState, type: MarkType) {
  const { empty, from, to, $from } = state.selection
  return empty ? !!type.isInSet(state.storedMarks ?? $from.marks()) : state.doc.rangeHasMark(from, to, type)
}

export function currentStyle(state: EditorState): string {
  const parent = state.selection.$from.parent
  if (parent.type === n.codeBlock) return 'code'
  if (parent.type === n.heading) return `h${parent.attrs.level}`
  return 'text'
}

export function setStyle(style: string): Command {
  if (style === 'code') return setBlockType(n.codeBlock!)
  if (style === 'text') return setBlockType(n.paragraph!)
  if (style === 'h1' || style === 'h2' || style === 'h3') {
    return setBlockType(n.heading!, { level: Number(style.slice(1)) })
  }
  return () => false
}

export function toggleList(type: NodeType): Command {
  return (state, dispatch) => {
    const list = around(state, ...lists)
    if (!list) return wrapInList(type)(state, dispatch)
    if (list.node.type === type) return outdent(state, dispatch)
    const items = list.node.children.map((child) => (child.type === n.listItem ? child : n.listItem!.create(null, child.content)))
    const tr = state.tr.replaceWith(list.pos, list.pos + list.node.nodeSize, type.create(null, Fragment.from(items)))
    dispatch?.(tr.setSelection(TextSelection.create(tr.doc, state.selection.anchor, state.selection.head)))
    return true
  }
}

export const toggleQuote: Command = (state, dispatch) => {
  const { $from, $to } = state.selection
  if (!around(state, n.blockquote!)) return wrapIn(n.blockquote!)(state, dispatch)
  const range = $from.blockRange($to, (node) => node.type === n.blockquote)
  const target = range && liftTarget(range)
  if (!range || target == null) return false
  dispatch?.(state.tr.lift(range, target))
  return true
}

export const addRule: Command = (state, dispatch) => {
  if (inCode(state)) return false
  dispatch?.(state.tr.replaceSelectionWith(n.horizontalRule!.create()).scrollIntoView())
  return true
}

export function currentLink(state: EditorState): string {
  const { $from } = state.selection
  const mark = m.link!.isInSet(state.storedMarks ?? $from.marks())
  return String(mark?.attrs.href ?? '')
}

export function setLink(href: string): Command {
  return (state, dispatch) => {
    const { empty, from, to } = state.selection
    const safe = isSafeLink(href)
    if (!safe) {
      if (empty) {
        dispatch?.(state.tr.removeStoredMark(m.link!))
      } else {
        dispatch?.(state.tr.removeMark(from, to, m.link!))
      }
      return true
    }
    const mark = m.link!.create({ href: safe })
    if (empty) {
      dispatch?.(state.tr.insertText(safe, from, to).addMark(from, from + safe.length, mark).removeStoredMark(m.link!))
    } else {
      dispatch?.(state.tr.addMark(from, to, mark))
    }
    return true
  }
}

const lineBreak: Command = (state, dispatch) => {
  if (inCode(state)) return false
  dispatch?.(state.tr.replaceSelectionWith(n.hardBreak!.create()).scrollIntoView())
  return true
}

function marked(delimiter: string, type: MarkType) {
  const [c] = delimiter
  const d = delimiter.replaceAll('*', '\\*')
  return new InputRule(new RegExp(`(?:^|[^${c}\\w])(${d}[^\\s${c}](?:[^${c}]*[^\\s${c}])?${d})$`), (state, match, start, end) => {
    const from = start + match[0].length - match[1]!.length
    const tr = state.tr.addMark(from, end, type.create())
    if (delimiter.length > 1) tr.delete(end - delimiter.length + 1, end)
    return tr.delete(from, from + delimiter.length).removeStoredMark(type)
  })
}

const rules = inputRules({
  rules: [
    textblockTypeInputRule(/^(#{1,3})\s$/, n.heading!, (match) => ({ level: match[1]!.length })),
    textblockTypeInputRule(/^```$/, n.codeBlock!),
    wrappingInputRule(/^\s*[-*]\s$/, n.bulletList!),
    wrappingInputRule(/^1\.\s$/, n.orderedList!),
    wrappingInputRule(/^\s*>\s$/, n.blockquote!),
    new InputRule(/^---$/, (state, _match, start, end) => {
      const line = state.doc.resolve(start)
      if (line.parent.type !== n.paragraph || end !== line.end()) return null
      const tr = state.tr.replaceWith(line.before(), line.after(), [n.horizontalRule!.create(), n.paragraph!.create()])
      return tr.setSelection(TextSelection.create(tr.doc, line.before() + 2))
    }),
    marked('**', m.strong!),
    marked('*', m.em!),
    marked('~~', m.strike!),
    marked('`', m.code!),
  ],
})

export const editorPlugins = [
  rules,
  history(),
  keymap({
    'Mod-z': undo,
    'Shift-Mod-z': redo,
    'Mod-y': redo,
    'Mod-b': toggleMark(m.strong!),
    'Mod-i': toggleMark(m.em!),
    'Mod-u': toggleMark(m.underline!),
    'Mod-e': toggleMark(m.code!),
    'Mod-]': indent,
    'Mod-[': outdent,
    Backspace: undoInputRule,
    'Shift-Enter': lineBreak,
    'Mod-Enter': exitCode,
    Enter: splitListItem(n.listItem!),
  }),
  keymap(baseKeymap),
]
