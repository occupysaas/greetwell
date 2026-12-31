<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Schemas } from '../api/client'

// What each teammate or team has now and did. It starts in the order of the names, and any
// column can sort it.
type Work = Schemas['ReportWork']
const { rows, title, nobody } = defineProps<{ rows: readonly Work[]; title: string; nobody: string }>()
const { t, locale } = useI18n()
const columns = computed(() => ([
  ['open', t('reports.open')], ['snoozed', t('reports.snoozed')], ['waiting', t('reports.waiting')],
  ['replies', t('reports.replies')], ['answered', t('reports.answered')], ['closed', t('reports.closed')],
] as const))
type Column = 'name' | (typeof columns.value)[number][0]
const by = ref<Column>('name')
const down = ref(false)
function sort(column: Column) {
  // The largest number first, but names from A.
  down.value = by.value === column ? !down.value : column !== 'name'
  by.value = column
}
const order = (column: Column) => (by.value === column ? (down.value ? 'descending' : 'ascending') : undefined)
const sorted = computed(() => {
  const column = by.value
  const all = [...rows]
  if (column === 'name') return down.value ? all.reverse() : all
  return all.sort((a, b) => (a[column] - b[column]) * (down.value ? -1 : 1))
})
const number = computed(() => new Intl.NumberFormat(locale.value))
const arrow = (column: Column) => (by.value === column ? (down.value ? '↓' : '↑') : '')
const button = 'min-h-11 cursor-pointer font-bold hover:text-accent'
</script>

<template>
  <!-- On a phone it scrolls by itself, also with the keyboard. -->
  <div role="region" :aria-label="title" tabindex="0" class="overflow-x-auto">
    <table class="w-full min-w-2xl text-start">
      <caption class="sr-only">{{ title }}</caption>
      <thead>
        <tr class="border-b-2 border-rule align-bottom text-sm">
          <th scope="col" :aria-sort="order('name')" class="py-1 pe-2 text-start"><button type="button" :class="button" class="text-start" @click="sort('name')">{{ t('reports.name') }} <span aria-hidden="true">{{ arrow('name') }}</span></button></th>
          <th v-for="[key, label] in columns" :key="key" scope="col" :aria-sort="order(key)" class="py-1 ps-3 text-end"><button type="button" :class="button" class="text-end" @click="sort(key)">{{ label }} <span aria-hidden="true">{{ arrow(key) }}</span></button></th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="row in sorted" :key="row.id ?? ''" class="border-b border-hair">
          <th scope="row" class="max-w-64 py-3 pe-2 text-start wrap-anywhere"><bdi>{{ row.name ?? nobody }}</bdi></th>
          <td v-for="[key] in columns" :key="key" class="py-3 ps-3 text-end">{{ number.format(row[key]) }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
