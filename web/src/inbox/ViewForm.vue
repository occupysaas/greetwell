<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import type { Choice } from '../ui/search'
import SearchFilters from './SearchFilters.vue'
import { sorts, states, ticketFilter, type TicketFilter, type Filter } from './filter'

// Saves a view, or changes `view`. A new one starts with what is shown now.
const props = defineProps<{ view?: Schemas['InboxView']; now: Filter; teammates: readonly Choice[]; teams: readonly Choice[] }>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ saved: [filter: Filter] }>()
const { t } = useI18n()
const values = reactive({ name: '', state: '', assignee: '', team: '', sort: '' })
const tickets = ref<TicketFilter>({})
const snapshot = () => JSON.stringify([values, tickets.value])
let before = ''
const problem = ref('')
watch(open, (shown) => {
  if (!shown) return
  const { name, state, assignee, team, sort } = props.view ?? { name: '', ...props.now }
  Object.assign(values, { name, state, assignee, team, sort })
  tickets.value = ticketFilter(props.view ?? props.now)
  before = snapshot()
  problem.value = ''
}, { immediate: true })
const dirty = computed(() => snapshot() !== before)
const people = computed(() => [{ value: 'any', label: t('inbox.anyone') }, { value: 'me', label: t('inbox.me') }, { value: 'none', label: t('inbox.nobody') }, ...props.teammates])
const groups = computed(() => [{ value: 'any', label: t('inbox.anyTeam') }, { value: 'mine', label: t('inbox.myTeams') }, { value: 'none', label: t('inbox.noTeam') }, ...props.teams])
const filter = () => ({ ...ticketFilter(tickets.value), state: values.state, assignee: values.assignee || 'any', team: values.team, sort: values.sort }) as Filter
function save() {
  problem.value = values.name.trim() ? '' : t('companies.nameMissing')
  if (problem.value) return
  const body = { name: values.name.trim(), ...filter() }
  return props.view
    ? api.PUT('/api/greetwell/1/inbox-views/{id}', { params: { path: { id: props.view.id } }, body })
    : api.POST('/api/greetwell/1/inbox-views', { body })
}
function refused(status: number) {
  problem.value = status === 409 ? t('inbox.viewExists') : status === 422 ? t('inbox.tooManyViews') : ''
  return !!problem.value
}
</script>

<template>
  <FormDialog @keydown.esc.capture.prevent v-model:open="open" :title="view ? t('inbox.editView') : t('inbox.saveView')" :dirty="dirty" :save="save" :refused="refused" @saved="emit('saved', filter())">
    <FormField :label="t('contacts.name')" :hint="t('inbox.viewHint')" :error="problem"><TextInput v-model="values.name" autocomplete="off" maxlength="100" dir="auto" /></FormField>
    <FormField :label="t('inbox.state')"><SelectInput v-model="values.state" :options="states.map((value) => ({ value, label: t(`inbox.${value}`) }))" /></FormField>
    <FormField :label="t('inbox.assignee')"><SearchInput v-model="values.assignee" :options="people" /></FormField>
    <FormField :label="t('inbox.team')"><SelectInput v-model="values.team" :options="groups" /></FormField>
    <FormField :label="t('inbox.order')"><SelectInput v-model="values.sort" :options="sorts.map((value) => ({ value, label: t(`inbox.sort.${value}`) }))" /></FormField>
    <SearchFilters :tickets="tickets" @tickets="tickets = $event" />
  </FormDialog>
</template>
