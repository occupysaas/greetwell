<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { nameOf, showTime } from '../contacts/text'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { useCursorList } from '../ui/cursorList'

// The conversations behind a number.
type Query = { from: string; to: string; timeZone: string; team: string; number: Number }
export type Number = 'fromCustomers' | 'fromTeam' | 'closed' | 'reopened' | 'noReply' | 'closedNoReply' | 'open' | 'snoozed' | 'waiting'
const { query } = defineProps<{ query: Query }>()
const { t } = useI18n()
const first = () => document.querySelector<HTMLElement>('dialog[open] [data-conversation]')
const list = useCursorList<Schemas['InboxItem']>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/reports/conversations', { params: { query: { ...query, ...(cursor && { cursor }) } } })
  return data && { results: data.conversations, _links: { next: data.next ?? undefined } }
}, first)
void list.restart()
const people = (c: Schemas['InboxItem']) => c.contacts.map(nameOf).join(', ') || t('contacts.unnamed')
const link = (c: Schemas['InboxItem']) => ({ path: '/inbox', query: { state: c.state, assignee: 'any', conversation: c.id } })
</script>

<template>
  <LoadingSpinner v-if="list.state === 'loading'" />
  <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!list.items.length" :title="t('inbox.none')" />
  <ul v-else class="divide-y divide-hair border-y border-hair">
    <li v-for="c in list.items" :key="c.id" class="relative px-2 py-3 hover:bg-tag">
      <RouterLink data-conversation :to="link(c)" class="inline-block min-h-6 font-bold wrap-anywhere after:absolute after:inset-0 focus-visible:-outline-offset-3"><bdi>{{ people(c) }}</bdi></RouterLink>
      <p v-if="c.title || c.last?.text" class="flex"><span class="min-w-0 truncate" dir="auto">{{ c.title || c.last?.text }}</span></p>
      <p class="flex flex-wrap gap-x-3 text-sm text-muted">
        <span>{{ t(`inbox.is.${c.state}`) }}</span>
        <time :datetime="new Date(c.activeAt * 1000).toISOString()">{{ showTime(c.activeAt) }}</time>
        <span v-if="c.assignee || c.team" class="wrap-anywhere"><bdi>{{ [c.assignee?.name, c.team?.name].filter(Boolean).join(' · ') }}</bdi></span>
      </p>
    </li>
  </ul>
  <ListPager :list="list" />
</template>
