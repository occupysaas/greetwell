<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import { nameOf } from '../contacts/text'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import type { Search } from '../ui/search'
import { internal, useTicketText, type Ticket } from './tickets'

const props = defineProps<{ id: string; inside: boolean; links: Ticket['links'] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const { summary } = useTicketText()
const other = ref('')
const error = ref('')
const search: Search = async (q, signal) => {
  const query = props.inside ? {} : { ticket: 'internal' as const }
  const { data } = q
    ? await api.GET('/api/greetwell/1/conversation-search', { params: { query: { ...query, q } }, signal })
    : await api.GET('/api/greetwell/1/inbox', { params: { query: { ...query, assignee: 'any' } }, signal })
  if (!data) throw new Error()
  const rows = data.conversations.filter(c => internal(c.ticket) !== props.inside && !props.links.some(l => l.id === c.id))
  return { more: !!data.next, options: rows.map(c => ({
    value: c.id, label: [c.ticket && summary(c.ticket), c.title, c.contacts.map(nameOf).join(', '), '#' + c.id].filter(Boolean).join(' · '),
  })) }
}
function save() {
  error.value = other.value ? '' : t('picker.choose')
  if (!other.value) return
  return api.PUT('/api/greetwell/1/inbox/{id}/links/{other}', { params: { path: { id: props.id, other: other.value } } })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="t('tickets.link')" :dirty="!!other" :save="save" :action="t('tickets.link')" @saved="emit('saved')" @keydown.esc.capture.prevent>
    <FormField :label="t(inside ? 'search.label' : 'tickets.internal')" :error="error"><SearchInput v-model="other" :search="search" /></FormField>
  </FormDialog>
</template>
