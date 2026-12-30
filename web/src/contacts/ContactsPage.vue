<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import FormField from '../ui/FormField.vue'
import PageHeader from '../ui/PageHeader.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import TextInput from '../ui/TextInput.vue'
import { useTabs } from '../ui/tabs'
import ContactForm from './ContactForm.vue'
import ContactList from './ContactList.vue'
import ContactProfile from './ContactProfile.vue'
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
  <PageHeader :title="t('contacts.title')"><AppButton v-if="session.may('write_contacts')" variant="primary" @click="adding = true">{{ t('contacts.new') }}</AppButton></PageHeader>
  <form role="search" class="max-w-xl" @submit.prevent>
    <FormField :label="t('contacts.search')"><TextInput v-model="typed" type="search" autocomplete="off" maxlength="60" /></FormField>
  </form>
  <TabList :label="t('contacts.title')" />
  <TabPanel v-for="view in views" :key="view" :tab="view" class="pt-4"><ContactList v-if="tab === view" ref="lists" :view="view" :search="search" /></TabPanel>
  <ContactForm v-model:open="adding" @saved="added" />
  <AppDialog v-model:open="open" large :title="name || t('contacts.person')" :dirty="dirty">
    <template #title><bdi>{{ name || t('contacts.person') }}</bdi></template>
    <ContactProfile v-if="id" :id="id" v-model:dirty="dirty" @name="name = $event" @changed="reload" @gone="gone" />
  </AppDialog>
</template>
