<script setup lang="ts">
import { onMounted, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useDelayed } from '../contacts/delayed'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import TextInput from '../ui/TextInput.vue'
import { useCursorList } from '../ui/cursorList'
import { useTabs } from '../ui/tabs'
import PersonForm from './PersonForm.vue'
import RoleForm from './RoleForm.vue'

// Who works here, and what each role may do. Only for administrators.
const { t } = useI18n()
const session = useSessionStore()
const tab = ref<string>('people')
useTabs(() => [{ key: 'people', label: t('team.people') }, { key: 'roles', label: t('team.roles') }], tab)

const typed = ref('')
const search = useDelayed(typed)
const people = useCursorList<Schemas['Person']>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/people', { params: { query: { ...(search.value && { q: search.value }), ...(cursor && { cursor }) } } })
  return data && { results: data.people, _links: { next: data.next ? `/?cursor=${data.next}` : undefined } }
})
watch(search, people.restart, { immediate: true })

const roles = shallowRef<Schemas['Role'][]>([])
const state = ref<'loading' | 'failed' | 'done'>('loading')
async function loadRoles() {
  const { data } = await api.GET('/api/greetwell/1/roles').catch(() => ({ data: undefined }))
  roles.value = data?.roles ?? []
  state.value = data ? 'done' : 'failed'
}
onMounted(loadRoles)
async function changed() {
  await Promise.all([people.reload(), loadRoles()])
  // It can be oneself.
  await session.check()
}

const person = shallowRef<Schemas['Person']>()
const role = shallowRef<Schemas['Role']>()
const editingPerson = ref(false)
const editingRole = ref(false)
const deleting = ref(false)
function editPerson(one?: Schemas['Person']) {
  person.value = one
  editingPerson.value = true
}
function editRole(one?: Schemas['Role']) {
  role.value = one
  editingRole.value = true
}
function askDelete(one: Schemas['Role']) {
  role.value = one
  deleting.value = true
}
const remove = () => api.DELETE('/api/greetwell/1/roles/{id}', { params: { path: { id: role.value!.id } } })
</script>

<template>
  <PageHeader :title="t('team.title')">
    <AppButton v-if="tab === 'people'" variant="primary" :disabled="state !== 'done'" @click="editPerson()">{{ t('team.addPerson') }}</AppButton>
    <AppButton v-else variant="primary" @click="editRole()">{{ t('team.addRole') }}</AppButton>
  </PageHeader>
  <TabList :label="t('team.title')" />
  <TabPanel tab="people" class="pt-4">
    <form role="search" class="max-w-xl" @submit.prevent>
      <FormField :label="t('team.search')"><TextInput v-model="typed" type="search" autocomplete="off" maxlength="60" /></FormField>
    </form>
    <LoadingSpinner v-if="people.state === 'loading'" />
    <EmptyState v-else-if="people.state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="people.reload()">{{ t('error.retry') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!people.items.length" :title="t('team.nobody')" :text="t('contacts.noneFound')" />
    <ul v-else class="divide-y divide-hair border-y border-hair">
      <li v-for="p in people.items" :key="p.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-2 py-2">
        <div class="min-w-0 grow">
          <p class="font-bold wrap-anywhere"><bdi>{{ p.name }}</bdi></p>
          <p class="text-muted wrap-anywhere"><bdi>{{ p.email }}</bdi></p>
        </div>
        <span v-if="!p.active" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('team.inactive') }}</span>
        <span class="text-muted wrap-anywhere"><bdi>{{ p.administrator ? t('account.administrator') : p.roleName }}</bdi></span>
        <AppButton :aria-label="`${t('action.edit')}: ${p.name}`" :disabled="state !== 'done'" @click="editPerson(p)">{{ t('action.edit') }}</AppButton>
      </li>
    </ul>
    <ListPager :list="people" />
  </TabPanel>
  <TabPanel tab="roles" class="pt-4">
    <p class="mb-4 max-w-prose text-muted">{{ t('team.rolesText') }}</p>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="loadRoles">{{ t('error.retry') }}</AppButton></EmptyState>
    <ul v-else class="divide-y divide-hair border-y border-hair">
      <li v-for="r in roles" :key="r.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-2 py-2">
        <div class="min-w-0 grow">
          <p class="font-bold wrap-anywhere"><bdi>{{ r.name }}</bdi></p>
          <p class="text-muted">{{ t(`sees.${r.conversations}`) }} · {{ t('team.count', { count: r.people }) }}</p>
        </div>
        <span v-if="r.standard" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('team.standard') }}</span>
        <AppButton :aria-label="`${t('action.edit')}: ${r.name}`" @click="editRole(r)">{{ t('action.edit') }}</AppButton>
        <AppButton v-if="!r.standard && !r.people" variant="danger" :aria-label="`${t('action.delete')}: ${r.name}`" @click="askDelete(r)">{{ t('action.delete') }}</AppButton>
      </li>
    </ul>
  </TabPanel>
  <PersonForm v-model:open="editingPerson" :person="person" :roles="roles" @saved="changed" />
  <RoleForm v-model:open="editingRole" :role="role" @saved="changed" />
  <ConfirmDialog v-model:open="deleting" :title="t('team.deleteTitle')" :text="t('team.deleteText', { name: role?.name ?? '' })" :action="t('action.delete')" :act="remove" @done="changed" />
</template>
