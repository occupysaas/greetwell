<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useTicketText } from '../tickets/tickets'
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
import { askFor, writeSearch, type Search } from './search'

// The conversations of a view, or with `search` those that have its words.
type Item = Schemas['InboxItem'] & Partial<Schemas['FoundConversation']>
const props = defineProps<{ filter: Filter; search?: Search }>()
const { summary, check } = useTicketText()
const { t, locale } = useI18n()
/** The status, if the server can't search for this. */
const refused = ref(0)
const list = useCursorList<Item>(async (cursor) => {
  const more = cursor && { cursor }
  const { data, response } = props.search
    ? await api.GET('/api/greetwell/1/conversation-search', { params: { query: { ...askFor(props.search), ...more } } })
    : await api.GET('/api/greetwell/1/inbox', { params: { query: { ...props.filter, ...more } } })
  if (data) void check(data.conversations.map(c => c.ticket))
  refused.value = props.search && [400, 422].includes(response.status) ? response.status : 0
  return data && { results: data.conversations, _links: { next: data.next ?? undefined } }
})
watch(() => JSON.stringify([props.filter, props.search]), list.restart, { immediate: true })
// A search looks again only if something in it changed, not with each message anywhere.
useLive((change) => change.kind === 'conversation' && (!props.search || list.items.some((c) => c.id === change.id)), list.refresh)

const now = useNow()
const due = (c: Item) => firstDue(c.clocks)
const people = (c: Item) => c.contacts.map(nameOf).join(', ') || t('contacts.unnamed')
/** What opens a conversation, at the message that was found. */
const opens = (c: Item) => ({ conversation: c.id, ...(c.found && { part: c.found.part }) })
const link = (c: Item) => ({ path: '/inbox', query: { ...(props.search ? writeSearch(props.search) : writeFilter(props.filter)), ...opens(c) } })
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
  const to = at < 0 ? undefined : list.items[at + step]
  return to && opens(to)
}
/** Goes to the first row once it is there. */
async function enter() {
  await nextTick()
  if (list.state === 'loading') await new Promise<void>((done) => watch(() => list.state, () => done(), { once: true, flush: 'post' }))
  rows()[0]?.focus()
}
defineExpose({ enter, move, beside, refresh: list.refresh })
</script>

<template>
  <LoadingSpinner v-if="list.state === 'loading'" />
  <EmptyState v-else-if="refused" :title="t('search.refused')" :text="t(refused === 422 ? 'search.broad' : 'search.words')" />
  <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!list.items.length" :title="t(search ? 'search.none' : 'inbox.none')" :text="t(search ? 'search.noneText' : 'inbox.noneText')" />
  <ul v-else class="divide-y divide-hair border-y border-hair">
    <li v-for="c in list.items" :key="c.id" class="relative flex items-start gap-3 px-2 py-3 hover:bg-tag" :class="{ 'border-s-4 border-s-selected-rule': !c.read }">
      <PersonAvatar :name="people(c)" />
      <div class="min-w-0 grow">
        <div class="flex flex-wrap items-baseline gap-x-3">
          <!-- The link covers the whole row. -->
          <RouterLink data-conversation :to="link(c)" class="inline-block min-h-6 min-w-0 grow wrap-anywhere after:absolute after:inset-0" :class="{ 'font-bold': !c.read }"><bdi>{{ people(c) }}</bdi><bdi v-if="c.ticket" class="block font-bold">{{ summary(c.ticket) }}</bdi></RouterLink>
          <span v-if="!c.read" class="rounded bg-selected px-2 text-sm font-bold text-selected-ink">{{ t('inbox.new') }}</span>
          <span v-if="c.mentioned" class="rounded bg-selected px-2 text-sm font-bold text-selected-ink">{{ t('mentions.you') }}</span>
          <time :datetime="new Date(c.activeAt * 1000).toISOString()" class="text-sm text-muted">{{ when(c.activeAt) }}</time>
        </div>
        <!-- `auto` cuts off the end of a text, also of one in the other direction. -->
        <p v-if="c.title" class="flex font-bold"><span class="min-w-0 truncate" dir="auto">{{ c.title }}</span></p>
        <p v-if="c.found" data-found class="line-clamp-2 wrap-anywhere text-muted"><span v-if="c.found.note" class="font-bold">{{ t('inbox.note') }}: </span><bdi><template v-for="(piece, i) in c.found.pieces" :key="i"><mark v-if="piece.marked" class="rounded bg-selected font-bold text-selected-ink">{{ piece.text }}</mark><template v-else>{{ piece.text }}</template></template></bdi></p>
        <p v-else-if="message(c)" class="flex gap-2 text-muted"><span v-if="c.last?.note" class="shrink-0 font-bold">{{ t('inbox.note') }}:</span><span class="min-w-0 truncate" dir="auto">{{ message(c) }}</span></p>
        <p class="flex flex-wrap gap-x-3 text-sm text-muted">
          <span v-if="search" class="font-bold">{{ t(`inbox.is.${c.state}`) }}</span>
          <span v-if="due(c)" data-due class="font-bold" :class="isLate(due(c)!, now) ? 'text-accent' : 'text-ink'">{{ dueText(due(c)!, now) }}</span>
          <span v-if="c.snoozedUntil">{{ t('inbox.until', { time: showTime(c.snoozedUntil) }) }}</span>
          <span v-else-if="c.waitingSince">{{ t('inbox.waiting', { time: when(c.waitingSince) }) }}</span>
          <span v-for="tg in c.tags" :key="tg.id" class="rounded bg-tag px-1.5 text-xs"><bdi>{{ tg.name }}</bdi></span>
          <span v-if="c.assignee || c.team" class="wrap-anywhere"><bdi>{{ [c.assignee?.name, c.team?.name].filter(Boolean).join(' · ') }}</bdi></span>
          <span v-else>{{ t('inbox.unassigned') }}</span>
        </p>
      </div>
    </li>
  </ul>
  <ListPager :list="list" />
</template>
