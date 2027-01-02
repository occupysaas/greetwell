<script setup lang="ts">
import { computed, nextTick, reactive, ref, useId, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import { useUnsaved } from '../app/unsaved'
import AppButton from '../ui/AppButton.vue'
import FormField from '../ui/FormField.vue'
import IconButton from '../ui/IconButton.vue'
import SelectInput from '../ui/SelectInput.vue'
import type { Choice } from '../ui/search'
import TextArea from '../ui/TextArea.vue'
import PickReply from './PickReply.vue'
import { useReload } from '../tickets/tickets'
import { asked, insertAt, stillNamed, suggested, type Colleague } from './mentions'

// Writes to the customer, or a note for the team. Each keeps its own text, so that
// what was meant as a note is never sent by choosing the other one.
type Kind = 'reply' | 'note'
type Destination = Schemas['InboxItem']['goes']
const props = defineProps<{ id: string; goes: Destination; internal: boolean; states: Choice[] }>()
const toCustomer = defineModel<boolean>('toCustomer', { default: false })
const dirty = defineModel<boolean>('dirty', { default: false })
const emit = defineEmits<{ sent: []; refresh: [] }>()
const { t } = useI18n()
const form = useTemplateRef<HTMLFormElement>('form')
const picker = useTemplateRef<HTMLInputElement>('picker')
const kind = ref<Kind>(props.internal ? 'note' : 'reply')
const ticketState = ref('')
const redefine = useReload()
watch(() => props.states, (now) => {
  if (!now.some((s) => s.value === ticketState.value)) ticketState.value = ''
})
// missing are the fields of a saved reply that had no value. mentions are who was chosen.
type Draft = { text: string; files: File[]; missing: string[]; mentions: Colleague[] }
const empty = (): Draft => ({ text: '', files: [], missing: [], mentions: [] })
const drafts = reactive<Record<Kind, Draft>>({ reply: empty(), note: empty() })
const draft = computed(() => drafts[kind.value])
// Keep the destination with the draft, even while writing a note.
const began = ref<Destination>()
const agreed = ref(false)
const conflict = ref(false)
watch(() => !!drafts.reply.text.trim() || !!drafts.reply.files.length, (hasDraft) => {
  began.value = hasDraft ? props.goes : undefined
  conflict.value = false
  agreed.value = false
}, { flush: 'sync' })
const changed = computed(() => began.value !== undefined && began.value !== props.goes)
watch(() => kind.value === 'reply' && !!drafts.reply.text.trim(), (yes) => (toCustomer.value = yes))
const problem = ref('')
const failed = ref('')
watch(() => props.goes, () => {
  agreed.value = false
  conflict.value = false
}, { flush: 'sync' })
const sending = ref(false)
const written = computed(() => !!ticketState.value || Object.values(drafts).some((d) => d.text.trim() || d.files.length))
watch(written, (yes) => (dirty.value = yes))
watch([kind, () => draft.value.text, () => draft.value.files], () => (problem.value = failed.value = ''))
useUnsaved(() => written.value)
/** What someone has to fill in before this is sent. */
const unfilled = computed(() => {
  const left = draft.value.missing.filter((field) => draft.value.text.includes(field))
  return left.length ? t('replies.missing', { fields: left.join(', ') }) : ''
})
const area = () => form.value?.querySelector('textarea') ?? undefined

const picking = ref(false)
async function insert(reply: Schemas['FilledReply']) {
  draft.value.missing.push(...reply.missing)
  // The dialog first closes and gives the focus back to the button.
  await new Promise((done) => setTimeout(done))
  const field = area()
  if (!field) return
  field.focus()
  insertAt(field, reply.text)
}

// Suggests colleagues after an @ in a note.
const listId = useId()
const colleagues = ref<Colleague[]>([])
async function loadColleagues() {
  const { data } = await api.GET('/api/greetwell/1/inbox/{id}/colleagues', { params: { path: { id: props.id } } }).catch(() => ({ data: undefined }))
  if (data) colleagues.value = data.colleagues
}
watch(kind, (now) => {
  if (now === 'note') void loadColleagues()
}, { immediate: true })
const typed = ref<{ start: number; query: string }>()
const active = ref(0)
let dismissed = -1
const options = computed(() => (kind.value === 'note' && typed.value ? suggested(colleagues.value, typed.value.query) : []))
function look() {
  const field = area()
  const now = field && document.activeElement === field && kind.value === 'note' ? asked(field.value, field.selectionStart) : undefined
  if (now?.start !== typed.value?.start || now?.query !== typed.value?.query) active.value = 0
  if (!now) dismissed = -1
  typed.value = now?.start === dismissed ? undefined : now
}
function mention(one: Colleague) {
  const field = area()
  if (!field || !typed.value) return
  drafts.note.mentions = [...drafts.note.mentions.filter((c) => c.id !== one.id), one]
  // Someone else's name can begin with this one. The list stays closed.
  dismissed = typed.value.start
  insertAt(field, `@${one.name} `, dismissed, field.selectionStart)
  look()
}
function startMention() {
  const field = area()
  if (!field) return
  field.focus()
  const before = field.value.slice(0, field.selectionStart)
  insertAt(field, /(^|[\s(])$/.test(before) ? '@' : ' @')
  dismissed = -1
  look()
}

const megabyte = 1 << 20
function attach(event: Event) {
  const input = event.target as HTMLInputElement
  const files = [...draft.value.files, ...(input.files ?? [])]
  input.value = '' // so that the same file can be chosen again
  if (files.length > 10 || files.some((f) => f.size > 10 * megabyte) || files.reduce((sum, f) => sum + f.size, 0) > 25 * megabyte) problem.value = t('inbox.filesTooLarge')
  else draft.value.files = files
}
const encoded = (file: File) => new Promise<string>((done, fail) => {
  const reader = new FileReader()
  reader.onload = () => done((reader.result as string).split(',')[1] ?? '')
  reader.onerror = () => fail(reader.error)
  reader.readAsDataURL(file)
})
type Sent = { response: Response; error?: Schemas['Error'] }
async function send() {
  if (sending.value) return
  // The kind and text of now, whatever is clicked while it is sent.
  const now = kind.value
  const state = ticketState.value
  const { text, files, mentions } = { ...drafts[now] }
  if (unfilled.value) return focusError(form.value)
  if (!text.trim() && !files.length) {
    problem.value = t('inbox.textMissing')
    return focusError(form.value)
  }
  if (now === 'reply' && changed.value && !agreed.value) return
  sending.value = true
  failed.value = ''
  const goes = agreed.value || began.value === undefined ? props.goes : began.value
  const reply = await (now === 'note' ? sendNote(text, files, mentions) : sendReply(text, files, goes, state)).catch(() => undefined)
  sending.value = false
  if (!reply?.response.ok) {
    if (now === 'reply' && reply?.response.status === 409) {
      agreed.value = false
      conflict.value = true
      emit('refresh')
      return
    }
    failed.value = reply?.response.status === 400 ? t(reply.error?.error?.fields?.mentions ? 'mentions.refused' : 'inbox.refused') : t('error.connection')
    if (now === 'note') void loadColleagues()
    else if (state && reply?.response.status === 400) void redefine()
    return
  }
  // What was typed since then stays.
  if (drafts[now].text === text) Object.assign(drafts[now], { text: '', missing: [], mentions: [] })
  drafts[now].files = drafts[now].files.filter((f) => !files.includes(f))
  if (now === 'reply' && ticketState.value === state) ticketState.value = ''
  if (kind.value === now && !props.internal) kind.value = 'reply'
  emit('sent')
}
const inBase64 = (files: File[]) => Promise.all(files.map(async (f) => ({ name: f.name, content_type: f.type || 'application/octet-stream', data: await encoded(f) })))
const sendReply = async (text: string, files: File[], goes: Destination, state: string): Promise<Sent> => api.POST('/api/greetwell/1/inbox/{id}/replies', {
  params: { path: { id: props.id } },
  body: { text, files: await inBase64(files), goes, ...(state && { ticketState: state }) },
})
const sendNote = async (text: string, files: File[], mentions: Colleague[]): Promise<Sent> => api.POST('/api/greetwell/1/inbox/{id}/notes', {
  params: { path: { id: props.id } },
  body: { text, files: await inBase64(files), mentions: stillNamed(text, mentions).map((c) => c.id) },
})
function keys(event: KeyboardEvent) {
  if (options.value.length && !event.isComposing && !event.ctrlKey && !event.metaKey && event.target === area()) {
    const count = options.value.length
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') active.value = (active.value + (event.key === 'ArrowDown' ? 1 : -1) + count) % count
    else if (event.key === 'Enter' && !event.shiftKey) mention(options.value[active.value]!)
    else if (event.key === 'Escape') {
      dismissed = typed.value!.start
      typed.value = undefined
    } else return
    return event.preventDefault()
  }
  if (event.key !== 'Enter' || !(event.ctrlKey || event.metaKey) || event.isComposing) return
  event.preventDefault()
  void send()
}
/** Chooses a kind and starts to write. */
async function write(which: Kind) {
  kind.value = props.internal ? 'note' : which
  await nextTick()
  const area = form.value?.querySelector('textarea')
  area?.focus()
  area?.scrollIntoView({ block: 'nearest' })
}
defineExpose({ write, pick: () => (picking.value = true) })
</script>

<template>
  <form ref="form" novalidate class="rounded border border-rule p-4" :class="{ 'bg-selected': kind === 'note' }" @submit.prevent="send" @keydown="keys">
    <div v-if="!internal" role="group" :aria-label="t('inbox.kind')" class="mb-3 flex flex-wrap gap-1">
      <AppButton variant="tab" :aria-pressed="kind === 'reply'" @click="write('reply')">{{ t('inbox.reply') }}</AppButton>
      <AppButton variant="tab" :aria-pressed="kind === 'note'" @click="write('note')">{{ t('inbox.note') }}</AppButton>
    </div>
    <div v-if="kind === 'reply'" aria-live="polite" class="mb-3">
      <p v-if="goes">{{ t(goes === 'chat' ? 'inbox.chat' : 'inbox.email') }}</p>
      <p v-if="changed || conflict" class="font-bold">{{ t('inbox.changed') }}</p>
      <label v-if="changed" class="flex items-center gap-2 font-bold">
        <input v-model="agreed" type="checkbox" /> {{ t('inbox.agree') }}
      </label>
    </div>
    <FormField :label="t(kind === 'note' ? 'inbox.noteText' : 'inbox.replyText')" :hint="t(kind === 'note' ? 'contacts.notesHint' : 'inbox.replyHint')" :error="problem || unfilled">
      <TextArea v-model="draft.text" maxlength="50000" :aria-autocomplete="kind === 'note' ? 'list' : undefined" :aria-controls="options.length ? listId : undefined"
        :aria-activedescendant="options.length ? `${listId}-${active}` : undefined" @input="look" @keyup="look" @click="look" @blur="typed = undefined" />
      <ul v-if="options.length" :id="listId" role="listbox" :aria-label="t('mentions.colleagues')" class="mt-1 rounded border border-rule bg-bg text-ink shadow-lg" @mousedown.prevent>
        <li v-for="(one, i) in options" :id="`${listId}-${i}`" :key="one.id" role="option" :aria-selected="i === active"
          class="flex min-h-11 cursor-pointer flex-wrap items-center gap-x-3 px-3 wrap-anywhere hover:bg-tag aria-selected:bg-selected aria-selected:text-selected-ink aria-selected:outline-2 aria-selected:-outline-offset-2" @click="mention(one)">
          <bdi class="font-bold">{{ one.name }}</bdi><bdi class="text-sm">{{ one.email }}</bdi>
        </li>
      </ul>
      <div aria-live="polite" class="sr-only">{{ options.length ? t('picker.suggested', { count: options.length }) : '' }}</div>
    </FormField>
    <ul v-if="draft.files.length" class="mb-4 flex flex-wrap gap-2" :aria-label="t('inbox.files')">
      <li v-for="(f, i) in draft.files" :key="i" class="flex min-w-0 items-center rounded bg-tag ps-3">
        <span class="min-w-0 wrap-anywhere"><bdi>{{ f.name }}</bdi></span>
        <IconButton icon="close" :label="t('picker.remove', { name: f.name })" @click="draft.files = draft.files.filter((_, j) => j !== i)" />
      </li>
    </ul>
    <div role="alert"><p v-if="failed" class="mb-4 font-bold text-accent">{{ failed }}</p></div>
    <div class="flex flex-wrap items-center gap-2">
      <FormField v-if="kind === 'reply' && states.length" :label="t('inbox.state')" class="w-full sm:w-56">
        <SelectInput v-model="ticketState" :options="[{ value: '', label: '—' }, ...states]" />
      </FormField>
      <AppButton type="submit" variant="primary" :aria-busy="sending" :disabled="kind === 'reply' && changed && !agreed">{{ sending ? t('state.loading') : t(kind === 'note' ? 'contacts.addNote' : 'inbox.send') }}</AppButton>
      <AppButton @click="picker?.click()">{{ t('inbox.attach') }}</AppButton>
      <AppButton @click="picking = true">{{ t('replies.one') }}</AppButton>
      <AppButton v-if="kind === 'note'" @click="startMention">{{ t('mentions.add') }}</AppButton>
      <input ref="picker" type="file" multiple class="hidden" @change="attach" />
    </div>
  </form>
  <PickReply :id="id" v-model:open="picking" @insert="insert" />
</template>
