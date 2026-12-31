<script setup lang="ts">
// Rich-text article editor using ProseMirror with roving-tabindex toolbar and Markdown input rules.
// Adapted from occupysaas/sophidora web/src/richtext/RichTextEditor.vue (commit 5d10fd8fdd514fe9d8769a08bf2c52fdb221ac44, Apache-2.0).
import { toggleMark } from 'prosemirror-commands'
import { EditorState, type Command } from 'prosemirror-state'
import { EditorView } from 'prosemirror-view'
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import {
  addRule,
  around,
  currentLink,
  currentList,
  currentStyle,
  editorPlugins,
  hasMark,
  inCode,
  redo,
  setLink,
  setStyle,
  toggleList,
  toggleQuote,
  undo,
} from './editorCommands'
import { articleSchema, docToHtml, htmlToDoc, isSafeLink } from './editorSchema'
import { useToolbar } from './toolbar'

const props = defineProps<{ initialHtml: string; disabled?: boolean; label: string }>()
const emit = defineEmits<{ change: [] }>()
const { t } = useI18n()

const host = useTemplateRef<HTMLElement>('host')
const { nodes: n, marks: m } = articleSchema
const state = shallowRef(EditorState.create({ doc: htmlToDoc(props.initialHtml), plugins: editorPlugins }))
let view: EditorView | undefined

defineExpose({
  read: () => docToHtml(state.value.doc),
  focus: () => view?.focus(),
})

const styleValue = computed({
  get: () => currentStyle(state.value),
  set: (v: string) => run(setStyle(v)),
})

const styleOptions = computed(() => [
  { value: 'text', label: t('help.editorText') },
  { value: 'h1', label: t('help.editorH1') },
  { value: 'h2', label: t('help.editorH2') },
  { value: 'h3', label: t('help.editorH3') },
  { value: 'code', label: t('help.editorCodeBlock') },
])

const linkOpen = ref(false)
const linkUrl = ref('')
const linkError = ref('')

function openLink() {
  linkUrl.value = currentLink(state.value)
  linkError.value = ''
  linkOpen.value = true
}

function applyLink() {
  const trimmed = linkUrl.value.trim()
  if (trimmed && !isSafeLink(trimmed)) {
    linkError.value = t('help.editorLinkInvalid')
    return
  }
  run(setLink(trimmed))
  linkOpen.value = false
  linkError.value = ''
}

function run(cmd: Command) {
  if (!view || props.disabled) return
  cmd(view.state, view.dispatch, view)
  view.focus()
}

const buttons = computed(() => {
  const s = state.value
  const code = inCode(s)
  return [
    { key: 'bold', label: t('help.editorBold'), short: 'B', active: hasMark(s, m.strong!), disabled: code || props.disabled, act: () => run(toggleMark(m.strong!)) },
    { key: 'italic', label: t('help.editorItalic'), short: 'I', active: hasMark(s, m.em!), disabled: code || props.disabled, act: () => run(toggleMark(m.em!)) },
    { key: 'underline', label: t('help.editorUnderline'), short: 'U', active: hasMark(s, m.underline!), disabled: code || props.disabled, act: () => run(toggleMark(m.underline!)) },
    { key: 'strike', label: t('help.editorStrike'), short: 'S', active: hasMark(s, m.strike!), disabled: code || props.disabled, act: () => run(toggleMark(m.strike!)) },
    { key: 'code', label: t('help.editorCode'), short: '</>', active: hasMark(s, m.code!), disabled: code || props.disabled, act: () => run(toggleMark(m.code!)) },
    { key: 'bullet', label: t('help.editorBulletList'), short: '•', active: currentList(s) === n.bulletList, disabled: code || props.disabled, act: () => run(toggleList(n.bulletList!)) },
    { key: 'ordered', label: t('help.editorOrderedList'), short: '1.', active: currentList(s) === n.orderedList, disabled: code || props.disabled, act: () => run(toggleList(n.orderedList!)) },
    { key: 'quote', label: t('help.editorQuote'), short: '“', active: !!around(s, n.blockquote!), disabled: code || props.disabled, act: () => run(toggleQuote) },
    { key: 'rule', label: t('help.editorRule'), short: '—', active: false, disabled: code || props.disabled, act: () => run(addRule) },
    { key: 'link', label: t('help.editorLink'), short: 'URL', active: !!currentLink(s), disabled: code || props.disabled, act: openLink },
    { key: 'undo', label: t('help.editorUndo'), short: '↶', active: false, disabled: !undo(s) || props.disabled, act: () => run(undo) },
    { key: 'redo', label: t('help.editorRedo'), short: '↷', active: false, disabled: !redo(s) || props.disabled, act: () => run(redo) },
  ]
})

const { current, stop, move } = useToolbar(buttons)

onMounted(() => {
  if (!host.value) return
  view = new EditorView(host.value, {
    state: state.value,
    editable: () => !props.disabled,
    attributes: {
      role: 'textbox',
      'aria-multiline': 'true',
      'aria-label': props.label,
      class: 'article-editor-body min-h-56 px-3 py-2 whitespace-pre-wrap wrap-anywhere',
    },
    dispatchTransaction(tr) {
      if (!view) return
      const next = view.state.apply(tr)
      view.updateState(next)
      state.value = next
      if (tr.docChanged) emit('change')
    },
  })
})

watch(() => props.disabled, () => {
  view?.setProps({ editable: () => !props.disabled })
})

onBeforeUnmount(() => {
  view?.destroy()
  view = undefined
})
</script>

<template>
  <div class="border-2 border-rule bg-bg">
    <div class="flex flex-wrap items-center gap-1 border-b-2 border-hair bg-tag p-1.5">
      <SelectInput v-model="styleValue" :aria-label="t('help.editorStyle')" :disabled="disabled" :options="styleOptions" class="!w-auto min-w-32" />
      <div role="toolbar" :aria-label="t('help.editorToolbar')" class="flex flex-wrap items-center gap-1" @keydown="move">
        <button
          v-for="(tool, index) in buttons"
          :key="tool.key"
          type="button"
          :tabindex="index === stop ? 0 : -1"
          :disabled="tool.disabled"
          :aria-label="tool.label"
          :aria-pressed="tool.active"
          :title="tool.label"
          class="min-h-9 min-w-9 border-2 px-2 text-sm font-bold disabled:opacity-40"
          :class="tool.active ? 'border-selected-rule bg-selected text-selected-ink' : 'border-transparent bg-bg text-ink hover:border-hair'"
          @focus="current = index"
          @click="tool.act()"
        >
          {{ tool.short }}
        </button>
      </div>
    </div>
    <div v-if="linkOpen" class="flex flex-wrap items-end gap-2 border-b-2 border-hair bg-tag p-2">
      <div class="min-w-48 grow">
        <label for="help-editor-link" class="block text-sm font-bold">{{ t('help.editorLinkUrl') }}</label>
        <TextInput id="help-editor-link" v-model="linkUrl" type="text" placeholder="https://example.com" autocomplete="off" @keydown.enter.prevent="applyLink" />
        <p v-if="linkError" role="alert" class="mt-1 text-sm font-bold text-accent">{{ linkError }}</p>
      </div>
      <AppButton variant="primary" @click="applyLink">{{ t('action.save') }}</AppButton>
      <AppButton @click="linkOpen = false">{{ t('action.cancel') }}</AppButton>
    </div>
    <div ref="host" />
  </div>
</template>

<style scoped>
:deep(.article-editor-body p) {
  margin: 0.5rem 0;
}
:deep(.article-editor-body h1) {
  font-size: 1.5rem;
  font-weight: 700;
  margin: 0.75rem 0 0.5rem;
  text-transform: none;
  letter-spacing: normal;
}
:deep(.article-editor-body h2) {
  font-size: 1.25rem;
  font-weight: 700;
  margin: 0.75rem 0 0.5rem;
  text-transform: none;
  letter-spacing: normal;
}
:deep(.article-editor-body h3) {
  font-size: 1.1rem;
  font-weight: 700;
  margin: 0.5rem 0 0.25rem;
}
:deep(.article-editor-body ul) {
  list-style: disc;
  padding-inline-start: 1.5rem;
  margin: 0.5rem 0;
}
:deep(.article-editor-body ol) {
  list-style: decimal;
  padding-inline-start: 1.5rem;
  margin: 0.5rem 0;
}
:deep(.article-editor-body blockquote) {
  border-inline-start: 4px solid var(--rule);
  padding-inline-start: 0.75rem;
  margin: 0.5rem 0;
  color: var(--muted);
}
:deep(.article-editor-body pre) {
  background: var(--tag);
  padding: 0.5rem 0.75rem;
  overflow-x: auto;
  font-family: ui-monospace, monospace;
}
:deep(.article-editor-body code) {
  background: var(--tag);
  padding: 0.1rem 0.25rem;
  font-family: ui-monospace, monospace;
}
:deep(.article-editor-body a) {
  color: var(--accent);
  text-decoration: underline;
}
</style>
