<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppButton from '../ui/AppButton.vue'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import type { Choice } from '../ui/search'
import { useStateNames, useTickets } from '../tickets/tickets'
import { states, type TicketFilter } from './filter'
import type { Search } from './search'

// Narrows down a search. Each change is a new search at once.
const props = defineProps<{ tickets: TicketFilter; collapsible?: boolean; search?: Search; teammates?: readonly Choice[]; teams?: readonly Choice[] }>()
const emit = defineEmits<{ change: [search: Search]; tickets: [value: TicketFilter] }>()
const { t } = useI18n()
const part = (key: Exclude<keyof Search, 'q'>, none: string) => computed({ get: () => props.search![key] as string, set: (value) => emit('change', { ...props.search, [key]: value || none } as Search) })
const [state, assignee, team, from, to] = [part('state', 'any'), part('assignee', 'any'), part('team', 'any'), part('from', ''), part('to', '')]
const people = computed(() => [{ value: 'any', label: t('inbox.anyone') }, { value: 'me', label: t('inbox.me') }, { value: 'none', label: t('inbox.nobody') }, ...(props.teammates ?? [])])
const groups = computed(() => [{ value: 'any', label: t('inbox.anyTeam') }, { value: 'mine', label: t('inbox.myTeams') }, { value: 'none', label: t('inbox.noTeam') }, ...(props.teams ?? [])])
const settings = useTickets()
const expanded = ref(false)
watch(() => !!(props.tickets.ticket || props.tickets.ticketType || props.tickets.ticketState), active => {
  if (active) expanded.value = true
}, { immediate: true })
const names = useStateNames()
function choice(key: keyof TicketFilter) {
  return computed({
    get: () => props.tickets[key] ?? '',
    set: (value: string) => emit('tickets', { ...props.tickets, [key]: value || undefined }),
  })
}
const ticket = choice('ticket')
const type = choice('ticketType')
const status = choice('ticketState')
const all = computed(() => ({ value: '', label: t('inbox.all') }))
</script>

<template>
  <div v-if="search" class="grid gap-x-4 sm:grid-cols-2 xl:grid-cols-3">
    <FormField :label="t('inbox.state')"><SelectInput v-model="state" :options="[{ value: 'any', label: t('search.anyState') }, ...states.map((value) => ({ value, label: t(`inbox.${value}`) }))]" /></FormField>
    <FormField :label="t('inbox.assignee')"><SearchInput v-model="assignee" :options="people" /></FormField>
    <FormField :label="t('inbox.team')"><SelectInput v-model="team" :options="groups" /></FormField>
    <FormField :label="t('search.from')"><TextInput v-model="from" type="date" min="1970-01-01" max="2200-12-31" /></FormField>
    <FormField :label="t('search.to')"><TextInput v-model="to" type="date" min="1970-01-01" max="2200-12-31" /></FormField>
  </div>
  <AppButton v-if="collapsible && settings.types.length" class="mb-4" :aria-expanded="expanded" @click="expanded = !expanded">{{ t('tickets.title') }}</AppButton>
  <div v-if="settings.types.length && (!collapsible || expanded)" class="grid gap-x-4 sm:grid-cols-3">
    <FormField :label="t('tickets.title')"><SelectInput v-model="ticket" :options="[all, { value: 'any', label: t('tickets.only') }, { value: 'customer', label: t('tickets.Customer') }, { value: 'internal', label: t('tickets.internal') }]" /></FormField>
    <FormField :label="t('tickets.type')"><SelectInput v-model="type" :options="[all, ...settings.types.map(row => ({ value: row.id, label: row.name }))]" /></FormField>
    <FormField :label="t('tickets.state')"><SelectInput v-model="status" :options="[all, ...settings.states.map(row => ({ value: row.id, label: names.team(row) }))]" /></FormField>
  </div>
</template>
