<script lang="ts">
type State = Schemas['DeskTicketState']
const customerKeys = {
  submitted: 'export.ticketSubmitted', in_progress: 'export.ticketInProgress',
  waiting_on_customer: 'export.ticketWaiting', resolved: 'export.ticketResolved',
}
export function useStateNames() {
  const { t } = useI18n()
  return {
    team: (state: State) => state.name ?? t(`tickets.${state.category}`),
    customer: (state: State) => state.customerName ?? t(customerKeys[state.category]),
  }
}
</script>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import CheckBox from '../ui/CheckBox.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

const props = defineProps<{ state?: State; full: boolean }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [] }>()
const { t } = useI18n()
const { team, customer } = useStateNames()
const row = props.state
const categories = computed(() => Object.keys(customerKeys).map(value => ({ value, label: t(`tickets.${value}`) })))
const initial = {
  category: row?.category ?? 'submitted', archived: row?.archived ?? false,
  name: row ? team(row) : '', customerName: row ? customer(row) : '',
}
const draft = reactive({ ...initial })
const errors = ref<Record<string, string>>({})
const limit = () => t('tickets.limit', { active: 20, total: 200 })
function save() {
  const problems: Record<string, string> = {}
  const body: Schemas['SaveTicketState'] = { archived: draft.archived }
  if (!row) body.category = draft.category
  for (const key of ['name', 'customerName'] as const) {
    const value = draft[key].trim()
    if (!value) problems[key] = t('email.nameRequired')
    else if ([...value].length > 255) problems[key] = t('tickets.length', { count: 255 })
    // Sending an unchanged translation would fix it in one language.
    else if (!row || value !== initial[key]) body[key] = value
  }
  if (row?.archived && !draft.archived && props.full) problems.archived = limit()
  errors.value = problems
  if (Object.keys(problems).length) return
  const sent = row ? api.PUT('/api/greetwell/1/ticket-states/{id}', { params: { path: { id: row.id } }, body })
    : api.POST('/api/greetwell/1/ticket-states', { body })
  return sent.then(reply => {
    const fields = reply.error?.error.fields
    if (fields?.archived) errors.value.archived = t('tickets.needed')
    if (fields?.state) errors.value[row ? 'archived' : 'name'] = limit()
    if (fields?.category) errors.value.category = t('picker.choose')
    if (fields?.name) errors.value[body.name ? 'name' : 'customerName'] = t('email.nameRequired')
    return reply
  })
}
</script>

<template>
  <FormDialog v-model:open="open" :title="row ? t('tickets.editState') : t('tickets.newState')" :dirty="JSON.stringify(draft) !== JSON.stringify(initial)" :save="save" :refused="() => !!Object.keys(errors).length" @saved="emit('saved')" @keydown.esc.capture.prevent>
    <FormField :label="t('tickets.teamName')" :error="errors.name"><TextInput v-model="draft.name" dir="auto" /></FormField>
    <FormField :label="t('tickets.customerName')" :error="errors.customerName"><TextInput v-model="draft.customerName" dir="auto" /></FormField>
    <FormField :label="t('tickets.category')" :error="errors.category"><SelectInput :model-value="draft.category" @update:model-value="draft.category = $event as State['category']" :options="categories" :disabled="!!row" /></FormField>
    <div v-if="row" tabindex="-1" :aria-invalid="!!errors.archived || undefined">
      <CheckBox v-model="draft.archived" :label="t('contacts.archived')" :hint="t('tickets.archiveState')" />
      <p v-if="errors.archived" role="alert" class="font-bold text-accent">{{ errors.archived }}</p>
    </div>
  </FormDialog>
</template>
