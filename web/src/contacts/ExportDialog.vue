<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import CheckBox from '../ui/CheckBox.vue'

// Downloads everything about a contact. The browser does it, because the file can be large.
const props = defineProps<{ id: string; name: string; privateTickets?: boolean }>()
const open = defineModel<boolean>('open', { required: true })
const { t, locale } = useI18n()
const notes = ref(false)
watch(open, () => (notes.value = false))
const address = computed(() => `/api/greetwell/1/contacts/${props.id}/export?${new URLSearchParams({ language: locale.value, ...(notes.value && { notes: 'true' }) })}`)
// The click has to reach the link before it goes.
const close = () => setTimeout(() => (open.value = false))
</script>

<template>
  <AppDialog @keydown.esc.capture.prevent v-model:open="open" :title="t('contacts.export')">
    <p class="wrap-anywhere">{{ t('contacts.exportText', { name }) }}</p>
    <p v-if="privateTickets" class="mt-4">{{ t('tickets.export') }}</p>
    <CheckBox v-model="notes" class="mt-4" :label="t('contacts.exportNotes')" :hint="t('contacts.exportNotesHint')" />
    <template #footer>
      <AppButton @click="open = false">{{ t('action.cancel') }}</AppButton>
      <AppButton :href="address" download @click="close">{{ t('contacts.download') }}</AppButton>
    </template>
  </AppDialog>
</template>
