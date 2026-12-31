<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useLive } from '../live/useLive'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import IconButton from '../ui/IconButton.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import { useCursorList } from '../ui/cursorList'
import AttachDialog from './AttachDialog.vue'
import CompanyForm from './CompanyForm.vue'
import TagBar from './TagBar.vue'
import { attributeFacts, useAttributes, type Values } from './attributes'
import { companyName, nameOf, showDate, webAddress } from './text'

const props = defineProps<{ id: string }>()
const emit = defineEmits<{ changed: []; gone: []; name: [name: string] }>()
const { t } = useI18n()
const session = useSessionStore()
const company = ref<Schemas['company']>()
const state = ref<'loading' | 'failed' | 'missing' | 'done'>('loading')
const heading = ref<HTMLElement>()
const people = useCursorList<Schemas['contact']>(async (after) => {
  const { data } = await api.GET('/companies/{company_id}/contacts', { params: { path: { company_id: props.id }, query: { per_page: 50, ...(after && { starting_after: after }) } } })
  const next = data?.pages?.next?.starting_after
  return data && { results: data.data ?? [], _links: { next: next ? `/?cursor=${next}` : undefined } }
}, () => heading.value ?? null)
let latest = 0
async function load() {
  const mine = ++latest
  const reply = await api.GET('/companies/{company_id}', { params: { path: { company_id: props.id } } }).catch(() => undefined)
  if (mine !== latest) return
  company.value = reply?.data
  state.value = reply?.data ? 'done' : reply?.response.status === 404 ? 'missing' : 'failed'
  if (reply?.data) emit('name', companyName(reply.data))
}
watch(() => props.id, () => {
  state.value = 'loading'
  void load()
  void people.restart()
}, { immediate: true })
useLive((change) => change.kind === 'company' && change.id === props.id, () => Promise.all([load(), people.refresh()]))
async function again() {
  await Promise.all([load(), people.reload()])
  emit('changed')
}

const { attributes, load: loadAttributes } = useAttributes('company')
void loadAttributes()
const facts = computed(() => {
  const c = company.value
  if (!c) return []
  return [
    { label: t('companies.website'), value: c.website, href: c.website && webAddress(c.website) },
    { label: t('companies.industry'), value: c.industry },
    { label: t('companies.size'), value: c.size },
    { label: t('companies.plan'), value: c.plan?.name },
    { label: t('companies.companyId'), value: c.company_id },
    { label: t('contacts.added'), value: c.created_at && showDate(c.created_at) },
    ...attributeFacts(attributes.value, (c.custom_attributes ?? {}) as Values),
  ].filter((f) => f.value || f.value === 0)
})
const companyTags = computed(() => (company.value?.tags?.tags ?? []).map((x) => ({ id: x.id!, name: x.name! })))
const companySegments = computed(() => company.value?.segments?.segments ?? [])
const attachCompanyTag = async (tagId: string) => {
  const { data } = await api.GET('/tags/{tag_id}', { params: { path: { tag_id: tagId } } })
  if (!data?.name) return false
  const res = await api.POST('/tags', { body: { name: data.name, companies: [{ id: props.id }] } as unknown as Schemas['tag_company_request'] })
  return !!res.data
}
const detachCompanyTag = async (tagId: string) => {
  const { data } = await api.GET('/tags/{tag_id}', { params: { path: { tag_id: tagId } } })
  if (!data?.name) return false
  const res = await api.POST('/tags', { body: { name: data.name, companies: [{ id: props.id, untag: true }] } as unknown as Schemas['untag_company_request'] })
  return !!res.data
}
const editing = ref(false)
const attaching = ref(false)
const deleting = ref(false)
const failed = ref(false)
const remove = () => api.DELETE('/companies/{company_id}', { params: { path: { company_id: props.id } } })
async function detach(id: string) {
  const reply = await api.DELETE('/contacts/{contact_id}/companies/{company_id}', { params: { path: { contact_id: id, company_id: props.id } } }).catch(() => undefined)
  failed.value = !reply?.response.ok
  if (!failed.value) await again()
}
</script>

<template>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'missing'" :title="t('companies.missing')" :text="t('companies.missingText')" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <div v-else-if="company" class="grid gap-6">
    <div class="flex flex-wrap justify-end gap-2">
      <AppButton v-if="session.may('write_contacts')" @click="editing = true">{{ t('action.edit') }}</AppButton>
      <AppButton v-if="session.may('delete_contacts')" variant="danger" @click="deleting = true">{{ t('action.delete') }}</AppButton>
      <div role="alert" class="w-full"><p v-if="failed" class="font-bold text-accent">{{ t('error.connection') }}</p></div>
    </div>
    <section>
      <h3 class="mb-2 font-bold">{{ t('contacts.details') }}</h3>
      <dl class="grid grid-cols-[repeat(auto-fit,minmax(min(100%,14rem),1fr))] gap-4">
        <div v-for="f in facts" :key="'key' in f ? f.key : f.label" class="min-w-0">
          <dt class="text-muted wrap-anywhere"><bdi>{{ f.label }}</bdi></dt>
          <dd class="wrap-anywhere"><a v-if="f.href" :href="f.href" target="_blank" rel="noopener noreferrer" class="inline-block min-h-6 underline"><bdi>{{ f.value }}</bdi></a><bdi v-else>{{ f.value }}</bdi></dd>
        </div>
      </dl>
    </section>
    <TagBar :tags="companyTags" :editable="session.may('write_contacts')" :attach="attachCompanyTag" :detach="detachCompanyTag" @changed="again" />
    <section v-if="companySegments.length">
      <h3 class="mb-2 font-bold">{{ t('c2.segmentsTitle') }}</h3>
      <div class="flex flex-wrap gap-2">
        <span v-for="seg in companySegments" :key="seg.id" class="rounded bg-tag px-2 py-0.5 text-sm"><bdi>{{ seg.name }}</bdi></span>
      </div>
    </section>
    <section>
      <div class="mb-2 flex flex-wrap items-center gap-3"><h3 ref="heading" tabindex="-1" class="grow font-bold">{{ t('companies.people') }}</h3><AppButton v-if="session.may('write_contacts')" @click="attaching = true">{{ t('companies.addPerson') }}</AppButton></div>
      <LoadingSpinner v-if="people.state === 'loading'" />
      <EmptyState v-else-if="people.state === 'failed'" quiet :title="t('error.title')" :text="t('error.text')"><AppButton @click="people.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
      <p v-else-if="!people.items.length" class="text-muted">{{ t('companies.noPeople') }}</p>
      <ul v-else class="divide-y divide-hair border-y border-hair">
        <li v-for="c in people.items" :key="c.id" class="flex items-center gap-3 py-1">
          <RouterLink :to="`/contacts?contact=${c.id}`" class="inline-block min-h-6 min-w-0 grow underline wrap-anywhere"><bdi>{{ nameOf(c) }}</bdi></RouterLink>
          <IconButton v-if="session.may('write_contacts')" icon="close" :label="t('picker.remove', { name: nameOf(c) })" @click="detach(c.id!)" />
        </li>
      </ul>
      <ListPager :list="people" />
    </section>
    <CompanyForm v-model:open="editing" :company="company" @saved="again" />
    <AttachDialog v-model:open="attaching" :company="id" @saved="again" />
    <ConfirmDialog v-model:open="deleting" :title="t('companies.deleteTitle')" :text="t('companies.deleteText', { name: companyName(company) })" :action="t('action.delete')" :act="remove" @done="emit('gone')" />
  </div>
</template>
