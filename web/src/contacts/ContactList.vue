<script setup lang="ts">
import { watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useLive } from '../live/useLive'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { useCursorList } from '../ui/cursorList'
import ContactMarks from './ContactMarks.vue'
import PersonAvatar from './PersonAvatar.vue'
import { nameOf } from './text'

const props = defineProps<{ view: 'users' | 'leads' | 'archived'; search: string; tag?: string; segment?: string }>()
const { t } = useI18n()
const list = useCursorList<Schemas['ContactSummary']>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/contacts', {
    params: {
      query: {
        view: props.view,
        ...(props.search && { q: props.search }),
        ...(props.tag && { tag: props.tag }),
        ...(props.segment && { segment: props.segment }),
        ...(cursor && { cursor }),
      },
    },
  })
  return data && { results: data.contacts, _links: { next: data.next ?? undefined } }
})
watch(() => [props.search, props.tag, props.segment], list.restart, { immediate: true })
useLive((change) => change.kind === 'contact', list.refresh)
defineExpose({ reload: list.reload })
</script>

<template>
  <LoadingSpinner v-if="list.state === 'loading'" />
  <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!list.items.length" :title="t('contacts.none')" :text="search ? t('contacts.noneFound') : t('contacts.noneText')" />
  <ul v-else class="divide-y divide-hair border-y border-hair">
    <li v-for="c in list.items" :key="c.id" class="relative flex items-center gap-3 px-2 py-2 hover:bg-tag">
      <PersonAvatar :name="nameOf(c)" />
      <div class="min-w-0 grow wrap-anywhere">
        <!-- The link covers the whole row. -->
        <RouterLink :to="`/contacts?contact=${c.id}`" class="inline-block min-h-6 font-bold after:absolute after:inset-0"><bdi>{{ nameOf(c) }}</bdi></RouterLink>
        <p v-if="c.name && (c.email || c.phone)" class="text-muted"><bdi>{{ c.email || c.phone }}</bdi></p>
      </div>
      <!-- The other tabs say it already. -->
      <ContactMarks :role="view === 'archived' ? c.role : undefined" :archived="false" :blocked="c.blocked" />
    </li>
  </ul>
  <ListPager :list="list" />
</template>
