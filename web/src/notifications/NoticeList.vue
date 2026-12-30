<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { api } from '../api/client'
import { showTime } from '../contacts/text'
import { useLive } from '../live/useLive'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { useCursorList } from '../ui/cursorList'
import { useNoticesStore } from './store'
import { noticeLink, noticeText, type Notice } from './text'

const props = defineProps<{ unread?: boolean }>()
const { t } = useI18n()
const notices = useNoticesStore()
const list = useCursorList<Notice>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/notifications', { params: { query: { ...(props.unread && { unread: 'true' as const }), ...(cursor && { cursor }) } } })
  return data && { results: data.notifications, _links: { next: data.next ?? undefined } }
})
void list.restart()
useLive((change) => change.kind === 'notification', list.refresh)

const failed = ref(false)
async function save(request: Promise<{ response: Response }>) {
  const reply = await request.catch(() => undefined)
  failed.value = !reply?.response.ok
  await Promise.all([list.refresh(), notices.count()])
}
const mark = (n: Notice) => save(api.PUT('/api/greetwell/1/notifications/{id}', { params: { path: { id: n.id } }, body: { read: !n.read } }))
/** What came after this list was shown stays unread. */
function readAll() {
  const newest = list.items[0]
  if (newest) void save(api.POST('/api/greetwell/1/notifications/read', { body: { upTo: newest.id } }))
}
defineExpose({ readAll })
</script>

<template>
  <div role="alert"><p v-if="failed" class="mb-4 font-bold text-accent">{{ t('error.connection') }}</p></div>
  <LoadingSpinner v-if="list.state === 'loading'" />
  <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!list.items.length" :title="t('notices.none')" :text="t('notices.noneText')" />
  <ul v-else class="divide-y divide-hair border-y border-hair">
    <li v-for="n in list.items" :key="n.id" :data-notice="n.kind" class="relative flex flex-wrap items-center gap-x-3 gap-y-1 px-2 py-3 hover:bg-tag" :class="{ 'border-s-4 border-s-selected-rule': !n.read }">
      <div class="min-w-0 grow basis-48">
        <!-- The link covers the whole row, but not the button. -->
        <RouterLink :to="noticeLink(n)" class="inline-block min-h-6 wrap-anywhere after:absolute after:inset-0" :class="{ 'font-bold': !n.read }"><bdi>{{ noticeText(n) }}</bdi></RouterLink>
        <p class="text-sm text-muted"><time :datetime="new Date(n.at * 1000).toISOString()">{{ showTime(n.at) }}</time></p>
      </div>
      <AppButton class="relative" :aria-label="`${n.read ? t('notices.markUnread') : t('notices.markRead')}: ${noticeText(n)}`" @click="mark(n)">{{ n.read ? t('notices.markUnread') : t('notices.markRead') }}</AppButton>
    </li>
  </ul>
  <ListPager :list="list" />
</template>
