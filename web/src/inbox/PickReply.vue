<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import SearchInput from '../ui/SearchInput.vue'
import type { Search } from '../ui/search'

// Finds a saved reply and shows it filled in for this conversation. It only goes into
// the form: nothing is sent from here.
const props = defineProps<{ id: string }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ insert: [reply: Schemas['FilledReply']] }>()
const { t } = useI18n()
const chosen = ref('')
const filled = ref<Schemas['FilledReply']>()
const failed = ref(false)
watch(open, (shown) => {
  if (shown) chosen.value = ''
})
const search: Search = async (text, signal) => {
  const { data } = await api.GET('/api/greetwell/1/saved-replies', { params: { query: { q: text } }, signal })
  if (!data) throw new Error()
  return { options: data.replies.map((r) => ({ value: r.id, label: r.shared ? r.name : `${r.name} (${t('replies.private')})` })), more: !!data.next }
}
let latest = 0
async function fill() {
  const mine = ++latest
  filled.value = undefined
  failed.value = false
  if (!chosen.value) return
  const { data } = await api.GET('/api/greetwell/1/inbox/{id}/saved-replies/{reply}', { params: { path: { id: props.id, reply: chosen.value } } }).catch(() => ({ data: undefined }))
  if (mine !== latest) return
  filled.value = data
  failed.value = !data
}
watch(chosen, fill)
function insert() {
  if (!filled.value) return
  open.value = false
  emit('insert', filled.value)
}
</script>

<template>
  <AppDialog v-model:open="open" :title="t('replies.one')">
    <FormField :label="t('replies.find')" :hint="t('replies.findHint')"><SearchInput v-model="chosen" :search="search" /></FormField>
    <div aria-live="polite">
      <template v-if="filled">
        <p v-if="filled.missing.length" class="mb-2 font-bold text-accent wrap-anywhere">{{ t('replies.missing', { fields: filled.missing.join(', ') }) }}</p>
        <p data-filled dir="auto" class="max-h-64 overflow-y-auto rounded border border-hair bg-tag p-3 whitespace-pre-wrap wrap-anywhere" tabindex="0">{{ filled.text }}</p>
      </template>
      <LoadingSpinner v-else-if="chosen && !failed" />
    </div>
    <div role="alert"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }} <AppButton @click="fill">{{ t('error.retry') }}</AppButton></p></div>
    <template #footer="{ close }">
      <AppButton @click="close">{{ t('action.cancel') }}</AppButton>
      <AppButton variant="primary" :disabled="!filled" @click="insert">{{ t('replies.insert') }}</AppButton>
    </template>
  </AppDialog>
</template>
