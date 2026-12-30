<script setup lang="ts">
import { computed, ref, watch } from 'vue'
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
import TextInput from '../ui/TextInput.vue'
import { useCursorList } from '../ui/cursorList'
import CompanyForm from './CompanyForm.vue'
import CompanyProfile from './CompanyProfile.vue'
import { useDelayed } from './delayed'
import { companyName } from './text'

const { t } = useI18n()
const session = useSessionStore()
const route = useRoute()
const router = useRouter()
const typed = ref('')
const search = useDelayed(typed)
const list = useCursorList<Schemas['CompanySummary']>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/companies', { params: { query: { ...(search.value && { q: search.value }), ...(cursor && { cursor }) } } })
  return data && { results: data.companies, _links: { next: data.next ?? undefined } }
})
watch(search, list.restart, { immediate: true })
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
  <PageHeader :title="t('companies.title')"><AppButton v-if="session.may('write_contacts')" variant="primary" @click="adding = true">{{ t('companies.new') }}</AppButton></PageHeader>
  <form role="search" class="max-w-xl" @submit.prevent>
    <FormField :label="t('companies.search')"><TextInput v-model="typed" type="search" autocomplete="off" maxlength="60" /></FormField>
  </form>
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
  <AppDialog v-model:open="open" large :title="name || t('contacts.company')">
    <template #title><bdi>{{ name || t('contacts.company') }}</bdi></template>
    <CompanyProfile v-if="id" :id="id" @name="name = $event" @changed="list.reload()" @gone="changed()" />
  </AppDialog>
</template>
