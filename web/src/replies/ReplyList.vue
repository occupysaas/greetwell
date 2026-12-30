<script setup lang="ts">
import { watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { useCursorList } from '../ui/cursorList'

type Saved = Schemas['SavedReply']
const props = defineProps<{ kind: 'shared' | 'private'; search: string; mayChange: boolean }>()
const emit = defineEmits<{ show: [reply: Saved]; edit: [reply: Saved]; remove: [reply: Saved] }>()
const { t } = useI18n()
const list = useCursorList<Saved>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/saved-replies', { params: { query: { kind: props.kind, ...(props.search && { q: props.search }), ...(cursor && { cursor }) } } })
  return data && { results: data.replies, _links: { next: data.next ?? undefined } }
})
watch(() => props.search, list.restart, { immediate: true })
defineExpose({ reload: list.reload })
</script>

<template>
  <LoadingSpinner v-if="list.state === 'loading'" />
  <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!list.items.length" :title="t('replies.none')" :text="search ? t('contacts.noneFound') : t(kind === 'shared' ? 'replies.none.shared' : 'replies.none.private')" />
  <ul v-else class="divide-y divide-hair border-y border-hair">
    <li v-for="r in list.items" :key="r.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-2 py-2">
      <div class="min-w-0 grow basis-48">
        <p class="font-bold wrap-anywhere"><bdi>{{ r.name }}</bdi></p>
        <p class="line-clamp-2 text-muted wrap-anywhere"><bdi>{{ r.text }}</bdi></p>
      </div>
      <div class="flex gap-2">
        <template v-if="mayChange">
          <AppButton :aria-label="`${t('action.edit')}: ${r.name}`" @click="emit('edit', r)">{{ t('action.edit') }}</AppButton>
          <AppButton variant="danger" :aria-label="`${t('action.delete')}: ${r.name}`" @click="emit('remove', r)">{{ t('action.delete') }}</AppButton>
        </template>
        <AppButton v-else :aria-label="`${t('replies.show')}: ${r.name}`" @click="emit('show', r)">{{ t('replies.show') }}</AppButton>
      </div>
    </li>
  </ul>
  <ListPager :list="list" />
</template>
