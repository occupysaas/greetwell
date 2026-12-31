<script setup lang="ts">
import { computed, onMounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import TextInput from '../ui/TextInput.vue'
import { useTabs } from '../ui/tabs'
import ContactForm from './ContactForm.vue'
import ContactList from './ContactList.vue'
import ContactProfile from './ContactProfile.vue'
import SegmentActions from './SegmentActions.vue'
import SegmentDialog from './SegmentDialog.vue'
import { useDelayed } from './delayed'

const { t } = useI18n()
const session = useSessionStore()
const route = useRoute()
const router = useRouter()
const views = ['users', 'leads', 'archived'] as const
const tab = ref<string>('users')
useTabs(() => [{ key: 'users', label: t('contacts.users') }, { key: 'leads', label: t('contacts.leads') }, { key: 'archived', label: t('contacts.archived') }], tab)
const typed = ref('')
const search = useDelayed(typed)
const lists = useTemplateRef('lists')
const reload = () => void lists.value?.forEach((list) => list?.reload())
const adding = ref(false)
const addingSegment = ref(false)
const segments = shallowRef<Schemas['SavedSegment'][]>([])
const tags = shallowRef<Schemas['TagSummary'][]>([])
const selectedSegment = ref('')
const selectedTag = ref('')
async function loadFilters() {
  const [sRes, tRes] = await Promise.all([
    api.GET('/api/greetwell/1/segments', { params: { query: { model: 'contact' } } }),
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
  reload()
}
function segmentGone() {
  selectedSegment.value = ''
  void loadFilters()
}

// The open profile is in the address, so that it can be linked to.
const id = computed(() => (typeof route.query.contact === 'string' ? route.query.contact : ''))
const show = (contact?: string) => router.push({ path: '/contacts', query: contact ? { contact } : {} })
const open = computed({ get: () => !!id.value, set: (shown) => void (shown || show()) })
const name = ref('')
const dirty = ref(false)
watch(id, () => {
  name.value = ''
  dirty.value = false
})
function gone(into?: string) {
  reload()
  void show(into)
}
function added(contact: string) {
  reload()
  void show(contact)
}
</script>

<template>
  <PageHeader :title="t('contacts.title')">
    <div class="flex flex-wrap gap-2">
      <AppButton v-if="session.may('write_contacts')" @click="addingSegment = true">{{ t('c2.newSegment') }}</AppButton>
      <AppButton v-if="session.may('write_contacts')" variant="primary" @click="adding = true">{{ t('contacts.new') }}</AppButton>
    </div>
  </PageHeader>
  <form role="search" class="grid max-w-3xl gap-x-4 sm:grid-cols-3" @submit.prevent>
    <FormField :label="t('contacts.search')"><TextInput v-model="typed" type="search" autocomplete="off" maxlength="60" /></FormField>
    <FormField v-if="segments.length" :label="t('c2.segment')">
      <SelectInput v-model="selectedSegment" :options="[{ value: '', label: t('c2.allSegments') }, ...segments.map((s) => ({ value: s.id, label: `${s.name} (${s.count})` }))]" />
    </FormField>
    <FormField v-if="tags.length" :label="t('c2.tag')">
      <SelectInput v-model="selectedTag" :options="[{ value: '', label: t('c2.allTags') }, ...tags.map((tg) => ({ value: tg.id, label: `${tg.name} (${tg.contacts})` }))]" />
    </FormField>
  </form>
  <SegmentActions v-if="segment && session.may('write_contacts')" :segment="segment" @saved="segmentChanged" @gone="segmentGone" />
  <TabList :label="t('contacts.title')" />
  <TabPanel v-for="view in views" :key="view" :tab="view" class="pt-4"><ContactList v-if="tab === view" ref="lists" :view="view" :search="search" :tag="selectedTag || undefined" :segment="selectedSegment || undefined" /></TabPanel>
  <ContactForm v-model:open="adding" @saved="added" />
  <SegmentDialog v-model:open="addingSegment" model="contact" @saved="segmentSaved" />
  <AppDialog v-model:open="open" large :title="name || t('contacts.person')" :dirty="dirty">
    <template #title><bdi>{{ name || t('contacts.person') }}</bdi></template>
    <ContactProfile v-if="id" :id="id" v-model:dirty="dirty" @name="name = $event" @changed="reload" @gone="gone" />
  </AppDialog>
</template>
