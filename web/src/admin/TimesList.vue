<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import TimesForm from './TimesForm.vue'
import { showLength, targets, type Times } from './times'

// The office hours and targets of everyone, and of each team.
const { t } = useI18n()
const found = shallowRef<{ standard: Schemas['ResponseTimes'] | null; teams: { id: string; name: string; times: Times | null }[] }>()
const failed = ref(false)
async function load() {
  failed.value = false
  const { data } = await api.GET('/api/greetwell/1/response-times').catch(() => ({ data: undefined }))
  if (data) found.value = data
  failed.value = !data
}
void load()

type Row = { id: string; name: string; times: Times | null }
const rows = computed<Row[]>(() => (found.value ? [{ id: 'standard', name: t('times.standard'), times: found.value.standard }, ...found.value.teams] : []))
function summary({ id, times }: Row) {
  if (!times) return id === 'standard' ? t('times.nothing') : t('times.usesStandard')
  const set = targets.filter(([field]) => times[field] !== null).map(([field, kind]) => `${t(`clock.${kind}`)} ${showLength(times[field])}`)
  return [times.zone.replaceAll('_', ' '), ...(set.length ? set : [t('times.exampleNone')])].join(' · ')
}
const chosen = shallowRef<Row>()
const editing = ref(false)
const removing = ref(false)
function edit(row: Row) {
  chosen.value = row
  editing.value = true
}
function askRemove(row: Row) {
  chosen.value = row
  removing.value = true
}
const remove = () => api.DELETE('/api/greetwell/1/response-times/{team}', { params: { path: { team: chosen.value!.id } } })
</script>

<template>
  <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="!found" />
  <ul v-else class="divide-y divide-hair border-y border-hair">
    <li v-for="row in rows" :key="row.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-2 py-2">
      <div class="min-w-0 grow basis-60">
        <p class="font-bold wrap-anywhere"><bdi>{{ row.name }}</bdi></p>
        <p v-if="row.id === 'standard'" class="text-sm text-muted">{{ t('times.standardText') }}</p>
        <p class="text-muted wrap-anywhere">{{ summary(row) }}</p>
      </div>
      <AppButton :aria-label="`${row.times || row.id === 'standard' ? t('action.edit') : t('times.own')}: ${row.name}`" @click="edit(row)">{{ row.times || row.id === 'standard' ? t('action.edit') : t('times.own') }}</AppButton>
      <AppButton v-if="row.times" variant="danger" :aria-label="`${t('times.remove')}: ${row.name}`" @click="askRemove(row)">{{ t('times.remove') }}</AppButton>
    </li>
  </ul>
  <TimesForm v-if="chosen" v-model:open="editing" :team="chosen.id" :name="chosen.name" :times="chosen.times" :from="found?.standard ?? null" @saved="load" />
  <ConfirmDialog v-model:open="removing" :title="t('times.removeTitle')" :text="t('times.removeText', { name: chosen?.name ?? '' })" :action="t('times.remove')" :act="remove" @done="load" />
</template>
