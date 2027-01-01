<script setup lang="ts">
import { computed, nextTick, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { useStateNames } from '../tickets/tickets'
import TicketStateForm from './TicketStateForm.vue'
import TicketTypeForm from './TicketTypeForm.vue'

const { t } = useI18n()
const { team, customer } = useStateNames()
const settings = shallowRef<Schemas['TicketSettings']>()
const failed = ref(false)
const loading = ref(false)
async function load() {
  if (loading.value) return
  loading.value = true
  failed.value = false
  const reply = await api.GET('/api/greetwell/1/ticket-types').catch(() => undefined)
  settings.value = reply?.data
  if (!rows.value.length) typePage.value = 0
  if (!stateRows.value.length) statePage.value = 0
  failed.value = !settings.value
  loading.value = false
}

const editingType = ref(false)
const editingState = ref(false)
const type = shallowRef<Schemas['DeskTicketType']>()
const state = shallowRef<Schemas['DeskTicketState']>()
const active = (row: { archived: boolean }) => !row.archived
const types = computed(() => settings.value?.types.filter(active) ?? [])
const states = computed(() => settings.value?.states.filter(active) ?? [])
// Reloading disables the restored button and can replace it entirely.
async function reload() {
  await nextTick()
  const button = document.activeElement
  await load()
  await nextTick()
  if (document.activeElement !== document.body) return
  if (button instanceof HTMLButtonElement && button.isConnected && !button.disabled) button.focus()
  else document.querySelector<HTMLElement>('[data-ticket-new]:enabled')?.focus()
}

const typeHeading = useTemplateRef<HTMLElement>('typeHeading')
const stateHeading = useTemplateRef<HTMLElement>('stateHeading')
const typePage = ref(0)
const statePage = ref(0)
watch(typePage, () => typeHeading.value?.focus(), { flush: 'post' })
watch(statePage, () => stateHeading.value?.focus(), { flush: 'post' })
const allTypes = computed(() => [...types.value, ...(settings.value?.types.filter(row => row.archived) ?? [])])
const allStates = computed(() => [...states.value, ...(settings.value?.states.filter(row => row.archived) ?? [])])
const rows = computed(() => allTypes.value.slice(typePage.value * 100, typePage.value * 100 + 100))
const stateRows = computed(() => allStates.value.slice(statePage.value * 100, statePage.value * 100 + 100))
const typeLimit = computed(() => types.value.length >= 100 || (settings.value?.types.length ?? 0) >= 1000)
const stateLimit = computed(() => states.value.length >= 20 || (settings.value?.states.length ?? 0) >= 200)
void load()
</script>

<template>
  <LoadingSpinner v-if="loading" />
  <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <div v-else-if="settings" class="space-y-4 wrap-anywhere">
    <EmptyState v-if="!rows.length" :title="t('tickets.title')" :text="t('tickets.intro')">
      <AppButton data-ticket-new variant="primary" :disabled="loading" @click="type = undefined; editingType = true">{{ t('tickets.newType') }}</AppButton>
    </EmptyState>
    <template v-else>
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 ref="typeHeading" tabindex="-1">{{ t('tickets.types') }}</h2>
        <AppButton data-ticket-new variant="primary" :disabled="loading || typeLimit" @click="type = undefined; editingType = true">{{ t('tickets.newType') }}</AppButton>
      </div>
      <p v-if="typeLimit" class="text-muted">{{ t('tickets.limit', { active: 100, total: 1000 }) }}</p>
      <ul class="divide-y divide-hair border-y border-hair">
        <li v-for="row in rows" :key="row.id" class="flex flex-wrap items-center gap-2 p-2">
          <div class="min-w-0 grow basis-60">
            <p class="font-bold"><bdi>{{ row.icon }} {{ row.name }}</bdi></p>
            <p class="text-muted">{{ t(`tickets.${row.category}`) }} · {{ t('tickets.count', { fields: row.fields.filter(active).length, states: row.states.length }) }}</p>
          </div>
          <span v-if="row.archived" class="rounded bg-tag px-2 text-sm">{{ t('contacts.archived') }}</span>
          <AppButton :aria-label="`${t('action.edit')}: ${row.name}`" :disabled="loading" @click="type = row; editingType = true">{{ t('action.edit') }}</AppButton>
        </li>
      </ul>
      <div v-if="allTypes.length > 100" class="flex flex-wrap gap-2">
        <AppButton :disabled="!typePage" @click="typePage--">{{ t('pager.previous') }}</AppButton>
        <AppButton :disabled="(typePage + 1) * 100 >= allTypes.length" @click="typePage++">{{ t('pager.next') }}</AppButton>
      </div>
    </template>
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 ref="stateHeading" tabindex="-1">{{ t('tickets.states') }}</h2>
      <AppButton :disabled="loading || stateLimit" @click="state = undefined; editingState = true">{{ t('tickets.newState') }}</AppButton>
    </div>
    <p v-if="stateLimit" class="text-muted">{{ t('tickets.limit', { active: 20, total: 200 }) }}</p>
    <ul class="divide-y divide-hair border-y border-hair">
      <li v-for="row in stateRows" :key="row.id" class="flex flex-wrap items-center gap-2 p-2">
        <div class="min-w-0 grow basis-60">
          <p class="font-bold"><bdi>{{ team(row) }}</bdi></p>
          <p class="text-muted">{{ t('tickets.customerName') }} · <bdi>{{ customer(row) }}</bdi></p>
        </div>
        <span v-if="row.archived" class="rounded bg-tag px-2 text-sm">{{ t('contacts.archived') }}</span>
        <AppButton :aria-label="`${t('action.edit')}: ${team(row)}`" :disabled="loading" @click="state = row; editingState = true">{{ t('action.edit') }}</AppButton>
      </li>
    </ul>
    <div v-if="allStates.length > 100" class="flex flex-wrap gap-2">
      <AppButton :disabled="!statePage" @click="statePage--">{{ t('pager.previous') }}</AppButton>
      <AppButton :disabled="(statePage + 1) * 100 >= allStates.length" @click="statePage++">{{ t('pager.next') }}</AppButton>
    </div>
    <TicketTypeForm v-if="editingType" v-model:open="editingType" :type="type" :states="states" :full="types.length >= 100" @saved="reload" />
    <TicketStateForm v-if="editingState" v-model:open="editingState" :state="state" :full="states.length >= 20" @saved="reload" />
  </div>
</template>
