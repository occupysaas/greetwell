<script setup lang="ts">
import { computed, nextTick, reactive, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { focusError } from '../app/focus'
import { useUnsaved } from '../app/unsaved'
import { noteHTML } from '../contacts/text'
import AppButton from '../ui/AppButton.vue'
import FormField from '../ui/FormField.vue'
import IconButton from '../ui/IconButton.vue'
import TextArea from '../ui/TextArea.vue'

// Writes to the customer, or a note for the team. Each keeps its own text, so that
// what was meant as a note is never sent by choosing the other one.
type Kind = 'reply' | 'note'
const props = defineProps<{ id: string; me: string }>()
const dirty = defineModel<boolean>('dirty', { default: false })
const emit = defineEmits<{ sent: [conversation: Schemas['conversation']] }>()
const { t } = useI18n()
const form = useTemplateRef<HTMLFormElement>('form')
const picker = useTemplateRef<HTMLInputElement>('picker')
const kind = ref<Kind>('reply')
const drafts = reactive<Record<Kind, { text: string; files: File[] }>>({ reply: { text: '', files: [] }, note: { text: '', files: [] } })
const draft = computed(() => drafts[kind.value])
const problem = ref('')
const failed = ref('')
const sending = ref(false)
const written = computed(() => Object.values(drafts).some((d) => d.text.trim() || d.files.length))
watch(written, (yes) => (dirty.value = yes))
watch([kind, () => draft.value.text, () => draft.value.files], () => (problem.value = failed.value = ''))
useUnsaved(() => written.value)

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
async function send() {
  if (sending.value) return
  // The kind and text of now, whatever is clicked while it is sent.
  const now = kind.value
  const { text, files } = { ...drafts[now] }
  if (!text.trim() && !files.length) {
    problem.value = t('inbox.textMissing')
    return focusError(form.value)
  }
  sending.value = true
  failed.value = ''
  const reply = await (async () => api.POST('/conversations/{conversation_id}/reply', {
    params: { path: { conversation_id: props.id } },
    body: {
      message_type: now === 'note' ? 'note' : 'comment', type: 'admin', admin_id: props.me,
      ...(text.trim() && { body: noteHTML(text) }),
      ...(files.length && { attachment_files: await Promise.all(files.map(async (f) => ({ name: f.name, content_type: f.type || 'application/octet-stream', data: await encoded(f) }))) }),
    },
  }))().catch(() => undefined)
  sending.value = false
  if (!reply?.data) {
    failed.value = reply?.response.status === 400 ? t('inbox.refused') : t('error.connection')
    return
  }
  // What was typed since then stays.
  if (drafts[now].text === text) drafts[now].text = ''
  drafts[now].files = drafts[now].files.filter((f) => !files.includes(f))
  if (kind.value === now) kind.value = 'reply'
  emit('sent', reply.data)
}
function keys(event: KeyboardEvent) {
  if (event.key !== 'Enter' || !(event.ctrlKey || event.metaKey) || event.isComposing) return
  event.preventDefault()
  void send()
}
/** Chooses a kind and starts to write. */
async function write(which: Kind) {
  kind.value = which
  await nextTick()
  const area = form.value?.querySelector('textarea')
  area?.focus()
  area?.scrollIntoView({ block: 'nearest' })
}
defineExpose({ write })
</script>

<template>
  <form ref="form" novalidate class="rounded border border-rule p-4" :class="{ 'bg-selected': kind === 'note' }" @submit.prevent="send" @keydown="keys">
    <div role="group" :aria-label="t('inbox.kind')" class="mb-3 flex flex-wrap gap-1">
      <AppButton variant="tab" :aria-pressed="kind === 'reply'" @click="write('reply')">{{ t('inbox.reply') }}</AppButton>
      <AppButton variant="tab" :aria-pressed="kind === 'note'" @click="write('note')">{{ t('inbox.note') }}</AppButton>
    </div>
    <FormField :label="t(kind === 'note' ? 'inbox.noteText' : 'inbox.replyText')" :hint="t(kind === 'note' ? 'contacts.notesHint' : 'inbox.replyHint')" :error="problem">
      <TextArea v-model="draft.text" maxlength="50000" />
    </FormField>
    <ul v-if="draft.files.length" class="mb-4 flex flex-wrap gap-2" :aria-label="t('inbox.files')">
      <li v-for="(f, i) in draft.files" :key="i" class="flex min-w-0 items-center rounded bg-tag ps-3">
        <span class="min-w-0 wrap-anywhere"><bdi>{{ f.name }}</bdi></span>
        <IconButton icon="close" :label="t('picker.remove', { name: f.name })" @click="draft.files = draft.files.filter((_, j) => j !== i)" />
      </li>
    </ul>
    <div role="alert"><p v-if="failed" class="mb-4 font-bold text-accent">{{ failed }}</p></div>
    <div class="flex flex-wrap items-center gap-2">
      <AppButton type="submit" variant="primary" :aria-busy="sending">{{ sending ? t('state.loading') : t(kind === 'note' ? 'contacts.addNote' : 'inbox.send') }}</AppButton>
      <AppButton @click="picker?.click()">{{ t('inbox.attach') }}</AppButton>
      <input ref="picker" type="file" multiple class="hidden" @change="attach" />
    </div>
  </form>
</template>
