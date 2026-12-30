<script setup lang="ts">
import { watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import PersonAvatar from '../contacts/PersonAvatar.vue'
import { nameOf, showDate, showTime } from '../contacts/text'
import { useLive } from '../live/useLive'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { useCursorList } from '../ui/cursorList'
import { dueText, firstDue, isLate, useNow } from './clocks'
import { writeFilter, type Filter } from './filter'

type Item = Schemas['InboxItem']
const props = defineProps<{ filter: Filter }>()
const { t, locale } = useI18n()
const list = useCursorList<Item>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/inbox', { params: { query: { ...props.filter, ...(cursor && { cursor }) } } })
  return data && { results: data.conversations, _links: { next: data.next ?? undefined } }
})
watch(() => JSON.stringify(props.filter), list.restart, { immediate: true })
useLive((change) => change.kind === 'conversation', list.refresh)

const now = useNow()
const due = (c: Item) => firstDue(c.clocks)
const people = (c: Item) => c.contacts.map(nameOf).join(', ') || t('contacts.unnamed')
const link = (c: Item) => ({ path: '/inbox', query: { ...writeFilter(props.filter), conversation: c.id } })
const today = (seconds: number) => new Date(seconds * 1000).toDateString() === new Date().toDateString()
const when = (seconds: number) => (today(seconds) ? new Intl.DateTimeFormat(locale.value, { timeStyle: 'short' }).format(seconds * 1000) : showDate(seconds))
const message = (c: Item) => c.last?.text || (c.last?.files ? t('inbox.file') : '')

const rows = () => [...document.querySelectorAll<HTMLElement>('[data-conversation]')]
/** Moves the focus to another row. */
function move(step: 1 | -1) {
  const all = rows()
  const at = all.indexOf(document.activeElement as HTMLElement)
  all[at < 0 ? 0 : Math.min(Math.max(at + step, 0), all.length - 1)]?.focus()
}
/** The conversation after or before one, if it is in this part of the list. */
function beside(id: string, step: 1 | -1) {
  const at = list.items.findIndex((c) => c.id === id)
  return at < 0 ? undefined : list.items[at + step]?.id
}
defineExpose({ move, beside, refresh: list.refresh })
</script>

<template>
  <LoadingSpinner v-if="list.state === 'loading'" />
  <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!list.items.length" :title="t('inbox.none')" :text="t('inbox.noneText')" />
  <ul v-else class="divide-y divide-hair border-y border-hair">
    <li v-for="c in list.items" :key="c.id" class="relative flex items-start gap-3 px-2 py-3 hover:bg-tag" :class="{ 'border-s-4 border-s-selected-rule': !c.read }">
      <PersonAvatar :name="people(c)" />
      <div class="min-w-0 grow">
        <div class="flex flex-wrap items-baseline gap-x-3">
          <!-- The link covers the whole row. -->
          <RouterLink data-conversation :to="link(c)" class="inline-block min-h-6 min-w-0 grow wrap-anywhere after:absolute after:inset-0" :class="{ 'font-bold': !c.read }"><bdi>{{ people(c) }}</bdi></RouterLink>
          <span v-if="!c.read" class="rounded bg-selected px-2 text-sm font-bold text-selected-ink">{{ t('inbox.new') }}</span>
          <span v-if="c.mentioned" class="rounded bg-selected px-2 text-sm font-bold text-selected-ink">{{ t('mentions.you') }}</span>
          <time :datetime="new Date(c.activeAt * 1000).toISOString()" class="text-sm text-muted">{{ when(c.activeAt) }}</time>
        </div>
        <p v-if="c.title" class="truncate font-bold"><bdi>{{ c.title }}</bdi></p>
        <p v-if="message(c)" class="flex gap-2 text-muted"><span v-if="c.last?.note" class="shrink-0 font-bold">{{ t('inbox.note') }}:</span><span class="min-w-0 truncate"><bdi>{{ message(c) }}</bdi></span></p>
        <p class="flex flex-wrap gap-x-3 text-sm text-muted">
          <span v-if="due(c)" data-due class="font-bold" :class="isLate(due(c)!, now) ? 'text-accent' : 'text-ink'">{{ dueText(due(c)!, now) }}</span>
          <span v-if="c.snoozedUntil">{{ t('inbox.until', { time: showTime(c.snoozedUntil) }) }}</span>
          <span v-else-if="c.waitingSince">{{ t('inbox.waiting', { time: when(c.waitingSince) }) }}</span>
          <span v-if="c.assignee || c.team" class="wrap-anywhere"><bdi>{{ [c.assignee?.name, c.team?.name].filter(Boolean).join(' · ') }}</bdi></span>
          <span v-else>{{ t('inbox.unassigned') }}</span>
        </p>
      </div>
    </li>
  </ul>
  <ListPager :list="list" />
</template>
