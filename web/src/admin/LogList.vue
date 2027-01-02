<script setup lang="ts">
import { computed, reactive, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useTeammates } from '../contacts/choices'
import { showTime } from '../contacts/text'
import { begins } from '../inbox/search'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import SearchInput from '../ui/SearchInput.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { useCursorList } from '../ui/cursorList'

// Who exported, deleted or changed access.
type Entry = Schemas['LogEntry']
const { t } = useI18n()
const teammates = useTeammates()
const filter = reactive({ kind: '', person: '', from: '', to: '' })
const people = computed(() => [{ value: '', label: t('log.anyone') }, ...teammates.value.map((a) => ({ value: a!.id!, label: a!.name! }))])
const kinds = computed(() => [{ value: '', label: t('log.everything') }, ...(['data', 'access', 'settings'] as const).map((value) => ({ value, label: t(`logKind.${value}`) }))])
const list = useCursorList<Entry>(async (cursor) => {
  const [from, to] = [begins(filter.from), begins(filter.to, 1)]
  const { data } = await api.GET('/api/greetwell/1/log', { params: { query: {
    ...(filter.kind && { kind: filter.kind as 'data' }), ...(filter.person && { person: filter.person }), ...(from !== undefined && { from }), ...(to !== undefined && { to }), ...(cursor && { cursor }),
  } } })
  return data && { results: data.entries, _links: { next: data.next ?? undefined } }
})
watch(filter, list.restart, { immediate: true })

const by = (e: Entry) => e.person?.name ?? t(`logSource.${e.source}`)
/** Values are words that the server knows, or text. */
function value(field: string, text: string) {
  if (field === 'permissions') return text.split(', ').map((p) => t(`permission.${p}`)).join(', ')
  if (field === 'conversations') return t(`sees.${text}`)
  if (['administrator', 'active', 'notes', 'enabled', 'is_default', 'intercom_compat'].includes(field)) return text === 'true' ? t('contacts.yes') : t('log.no')
  return text
}
function label(e: Entry) {
  if (e.action.startsWith('ticket_field_')) {
    if (e.label === '_default_title_') return t('help.articleTitle')
    if (e.label === '_default_description_') return t('c2.description')
  }
  return e.label
}
const lists = ['permissions', 'members', 'languages', 'allowed_origins']
function changed({ field, before, after }: Entry['changes'][number]) {
  const [old, now] = [before && value(field, before), after && value(field, after)]
  // A list says what came and went, everything else what it was and is.
  if (lists.includes(field)) return [old && t('log.removed', { what: old }), now && t('log.added', { what: now })].filter(Boolean).join(' · ')
  return old && now ? t('log.fromTo', { before: old, after: now }) : field === 'days' && !now ? t('privacy.forever') : now || old || t('log.changed')
}
</script>

<template>
  <FormRow>
    <FormField :label="t('log.kind')"><SelectInput v-model="filter.kind" :options="kinds" /></FormField>
    <FormField :label="t('log.person')"><SearchInput v-model="filter.person" :options="people" /></FormField>
    <FormField :label="t('log.from')"><TextInput v-model="filter.from" type="date" min="2020-01-01" max="2200-12-31" /></FormField>
    <FormField :label="t('log.to')"><TextInput v-model="filter.to" type="date" min="2020-01-01" max="2200-12-31" /></FormField>
  </FormRow>
  <LoadingSpinner v-if="list.state === 'loading'" />
  <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!list.items.length" :title="t('log.none')" :text="t('log.noneText')" />
  <ul v-else class="divide-y divide-hair border-y border-hair" :aria-label="t('log.title')">
    <li v-for="e in list.items" :key="e.id" class="px-2 py-2 wrap-anywhere" :data-action="e.action">
      <p><span class="font-bold">{{ t(`logAction.${e.action}`) }}</span><template v-if="e.label">: <bdi>{{ label(e) }}</bdi></template><template v-if="e.count !== null"> ({{ e.count }})</template></p>
      <dl v-if="e.changes.length" class="text-sm">
        <div v-for="(c, i) in e.changes" :key="i"><dt class="inline text-muted">{{ t(`logField.${c.field}`) }}: </dt><dd class="inline"><bdi>{{ changed(c) }}</bdi></dd></div>
      </dl>
      <p class="text-sm text-muted">
        {{ showTime(e.at) }} · <bdi>{{ by(e) }}</bdi><template v-if="e.token"> · {{ t('log.token', { name: e.token }) }}</template><template v-if="e.subject && !e.label"> · {{ t('log.id', { id: e.subject }) }}</template>
      </p>
    </li>
  </ul>
  <ListPager :list="list" />
</template>
