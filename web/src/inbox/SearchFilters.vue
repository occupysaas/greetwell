<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import FormField from '../ui/FormField.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import type { Choice } from '../ui/search'
import { states } from './filter'
import type { Search } from './search'

// Narrows down a search. Each change is a new search at once.
const props = defineProps<{ search: Search; teammates: readonly Choice[]; teams: readonly Choice[] }>()
const emit = defineEmits<{ change: [search: Search] }>()
const { t } = useI18n()
const part = (key: Exclude<keyof Search, 'q'>, none: string) => computed({ get: () => props.search[key] as string, set: (value) => emit('change', { ...props.search, [key]: value || none } as Search) })
const [state, assignee, team, from, to] = [part('state', 'any'), part('assignee', 'any'), part('team', 'any'), part('from', ''), part('to', '')]
const people = computed(() => [{ value: 'any', label: t('inbox.anyone') }, { value: 'me', label: t('inbox.me') }, { value: 'none', label: t('inbox.nobody') }, ...props.teammates])
const groups = computed(() => [{ value: 'any', label: t('inbox.anyTeam') }, { value: 'mine', label: t('inbox.myTeams') }, { value: 'none', label: t('inbox.noTeam') }, ...props.teams])
</script>

<template>
  <div class="grid gap-x-4 sm:grid-cols-2 xl:grid-cols-3">
    <FormField :label="t('inbox.state')"><SelectInput v-model="state" :options="[{ value: 'any', label: t('search.anyState') }, ...states.map((value) => ({ value, label: t(`inbox.${value}`) }))]" /></FormField>
    <FormField :label="t('inbox.assignee')"><SearchInput v-model="assignee" :options="people" /></FormField>
    <FormField :label="t('inbox.team')"><SelectInput v-model="team" :options="groups" /></FormField>
    <FormField :label="t('search.from')"><TextInput v-model="from" type="date" min="1970-01-01" max="2200-12-31" /></FormField>
    <FormField :label="t('search.to')"><TextInput v-model="to" type="date" min="1970-01-01" max="2200-12-31" /></FormField>
  </div>
</template>
