<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { useLive } from '../live/useLive'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import { useCursorList } from '../ui/cursorList'
import CompanyForm from './CompanyForm.vue'
import CompanyProfile from './CompanyProfile.vue'
import SegmentActions from './SegmentActions.vue'
import SegmentDialog from './SegmentDialog.vue'
import { useDelayed } from './delayed'
import { companyName } from './text'

const { t } = useI18n()
const session = useSessionStore()
const route = useRoute()
const router = useRouter()
const typed = ref('')
const search = useDelayed(typed)
const segments = shallowRef<Schemas['SavedSegment'][]>([])
const tags = shallowRef<Schemas['TagSummary'][]>([])
const selectedSegment = ref('')
const selectedTag = ref('')
const addingSegment = ref(false)
async function loadFilters() {
  const [sRes, tRes] = await Promise.all([
    api.GET('/api/greetwell/1/segments', { params: { query: { model: 'company' } } }),
    api.GET('/api/greetwell/1/tags'),
  ]).catch(() => [undefined, undefined])
  segments.value = sRes?.data?.segments ?? []
  tags.value = tRes?.data?.tags ?? []
}
onMounted(loadFilters)
function segmentSaved(segId: string) {
  void loadFilters()
  if (segId) selectedSegment.value = segId
}
const segment = computed(() => segments.value.find((s) => s.id === selectedSegment.value))
function segmentChanged() {
  void loadFilters()
  void list.reload()
}
function segmentGone() {
  selectedSegment.value = ''
  void loadFilters()
}
const list = useCursorList<Schemas['CompanySummary']>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/companies', {
    params: {
      query: {
        ...(search.value && { q: search.value }),
        ...(selectedTag.value && { tag: selectedTag.value }),
        ...(selectedSegment.value && { segment: selectedSegment.value }),
        ...(cursor && { cursor }),
      },
    },
  })
  return data && { results: data.companies, _links: { next: data.next ?? undefined } }
})
watch([search, selectedTag, selectedSegment], list.restart, { immediate: true })
useLive((change) => change.kind === 'company', list.refresh)
const adding = ref(false)

const id = computed(() => (typeof route.query.company === 'string' ? route.query.company : ''))
const show = (company?: string) => router.push({ path: '/companies', query: company ? { company } : {} })
const open = computed({ get: () => !!id.value, set: (shown) => void (shown || show()) })
const name = ref('')
watch(id, () => (name.value = ''))
function changed(company?: string) {
  void list.reload()
  void show(company)
}
</script>

<template>
  <PageHeader :title="t('companies.title')">
    <div class="flex flex-wrap gap-2">
      <AppButton v-if="session.may('write_contacts')" @click="addingSegment = true">{{ t('c2.newSegment') }}</AppButton>
      <AppButton v-if="session.may('write_contacts')" variant="primary" @click="adding = true">{{ t('companies.new') }}</AppButton>
    </div>
  </PageHeader>
  <form role="search" class="grid max-w-3xl gap-x-4 sm:grid-cols-3" @submit.prevent>
    <FormField :label="t('companies.search')"><TextInput v-model="typed" type="search" autocomplete="off" maxlength="60" /></FormField>
    <FormField v-if="segments.length" :label="t('c2.segment')">
      <SelectInput v-model="selectedSegment" :options="[{ value: '', label: t('c2.allSegments') }, ...segments.map((s) => ({ value: s.id, label: `${s.name} (${s.count})` }))]" />
    </FormField>
    <FormField v-if="tags.length" :label="t('c2.tag')">
      <SelectInput v-model="selectedTag" :options="[{ value: '', label: t('c2.allTags') }, ...tags.map((tg) => ({ value: tg.id, label: `${tg.name} (${tg.companies})` }))]" />
    </FormField>
  </form>
  <SegmentActions v-if="segment && session.may('write_contacts')" :segment="segment" @saved="segmentChanged" @gone="segmentGone" />
  <LoadingSpinner v-if="list.state === 'loading'" />
  <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
  <EmptyState v-else-if="!list.items.length" :title="t('companies.none')" :text="search ? t('contacts.noneFound') : t('companies.noneText')" />
  <ul v-else class="divide-y divide-hair border-y border-hair">
    <li v-for="c in list.items" :key="c.id" class="relative flex min-h-14 items-center gap-3 px-2 py-2 hover:bg-tag">
      <RouterLink :to="`/companies?company=${c.id}`" class="inline-block min-h-6 min-w-0 grow font-bold wrap-anywhere after:absolute after:inset-0"><bdi>{{ companyName(c) }}</bdi></RouterLink>
      <span class="text-muted">{{ t('companies.users', { count: c.users }) }}</span>
    </li>
  </ul>
  <ListPager :list="list" />
  <CompanyForm v-model:open="adding" @saved="changed" />
  <SegmentDialog v-model:open="addingSegment" model="company" @saved="segmentSaved" />
  <AppDialog v-model:open="open" large :title="name || t('contacts.company')">
    <template #title><bdi>{{ name || t('contacts.company') }}</bdi></template>
    <CompanyProfile v-if="id" :id="id" @name="name = $event" @changed="list.reload()" @gone="changed()" />
  </AppDialog>
</template>
