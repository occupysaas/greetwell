<script setup lang="ts">
import { onMounted, ref, shallowRef, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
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
import LogList from './LogList.vue'
import AttributesTags from './AttributesTags.vue'
import PersonForm from './PersonForm.vue'
import PrivacySettings from './PrivacySettings.vue'
import RoleForm from './RoleForm.vue'
import TeamForm from './TeamForm.vue'
import TicketsPage from './TicketsPage.vue'
import TimesList from './TimesList.vue'
import WidgetSettings from './WidgetSettings.vue'

// Who works here, in which teams, and what each role may do. Only for administrators.
const { t } = useI18n()
const session = useSessionStore()
const route = useRoute()
const router = useRouter()
const tab = ref<string>('people')
// A flood notice can open the widget even when Team is already open.
watch(() => route.query.tab, (value) => {
  if (value === 'widget') tab.value = 'widget'
}, { immediate: true })
watch(tab, (value) => {
  if (value !== 'widget' && route.query.tab === 'widget') void router.replace({ query: { ...route.query, tab: undefined } })
})
useTabs(() => [{ key: 'people', label: t('team.people') }, { key: 'teams', label: t('team.teams') }, { key: 'roles', label: t('team.roles') }, { key: 'times', label: t('times.title') }, { key: 'attributes', label: t('c2.tabTitle') }, { key: 'tickets', label: t('tickets.title') }, { key: 'privacy', label: t('privacy.title') }, { key: 'log', label: t('log.title') }, { key: 'widget', label: t('widget.title') }], tab)

const typed = ref('')
const search = useDelayed(typed)
const people = useCursorList<Schemas['Person']>(async (cursor) => {
  const { data } = await api.GET('/api/greetwell/1/people', { params: { query: { ...(search.value && { q: search.value }), ...(cursor && { cursor }) } } })
  return data && { results: data.people, _links: { next: data.next ? `/?cursor=${data.next}` : undefined } }
})
watch(search, people.restart, { immediate: true })

const roles = shallowRef<Schemas['Role'][]>([])
const teams = shallowRef<Schemas['team'][]>([])
const state = ref<'loading' | 'failed' | 'done'>('loading')
async function loadRest() {
  const replies = await Promise.all([api.GET('/api/greetwell/1/roles'), api.GET('/teams')]).catch(() => undefined)
  roles.value = replies?.[0].data?.roles ?? []
  teams.value = replies?.[1].data?.teams ?? []
  state.value = replies?.every((r) => r.data) ? 'done' : 'failed'
}
onMounted(loadRest)
async function changed() {
  await Promise.all([people.reload(), loadRest()])
  // It can be oneself.
  await session.check()
}

const person = shallowRef<Schemas['Person']>()
const role = shallowRef<Schemas['Role']>()
const team = shallowRef<Schemas['team']>()
const editingTeam = ref(false)
const deletingTeam = ref(false)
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
function editTeam(one?: Schemas['team']) {
  team.value = one
  editingTeam.value = true
}
function askDeleteTeam(one: Schemas['team']) {
  team.value = one
  deletingTeam.value = true
}
const removeTeam = () => api.DELETE('/api/greetwell/1/teams/{id}', { params: { path: { id: team.value!.id! } } })
const remove = () => api.DELETE('/api/greetwell/1/roles/{id}', { params: { path: { id: role.value!.id } } })
</script>

<template>
  <PageHeader :title="t('team.title')">
    <AppButton v-if="tab === 'people'" variant="primary" :disabled="state !== 'done'" @click="editPerson()">{{ t('team.addPerson') }}</AppButton>
    <AppButton v-else-if="tab === 'teams'" variant="primary" @click="editTeam()">{{ t('team.addTeam') }}</AppButton>
    <AppButton v-else-if="tab === 'roles'" variant="primary" @click="editRole()">{{ t('team.addRole') }}</AppButton>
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
  <TabPanel tab="teams" class="pt-4">
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="loadRest">{{ t('error.retry') }}</AppButton></EmptyState>
    <EmptyState v-else-if="!teams.length" :title="t('team.noTeams')" :text="t('team.noTeamsText')" />
    <ul v-else class="divide-y divide-hair border-y border-hair">
      <li v-for="one in teams" :key="one.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-2 py-2">
        <div class="min-w-0 grow">
          <p class="font-bold wrap-anywhere"><bdi>{{ one.name }}</bdi></p>
          <p class="text-muted">{{ t(`shares.${one.distribution_method}`) }} · {{ t('team.count', { count: one.admin_ids?.length ?? 0 }) }}</p>
        </div>
        <AppButton :aria-label="`${t('action.edit')}: ${one.name}`" @click="editTeam(one)">{{ t('action.edit') }}</AppButton>
        <AppButton variant="danger" :aria-label="`${t('action.delete')}: ${one.name}`" @click="askDeleteTeam(one)">{{ t('action.delete') }}</AppButton>
      </li>
    </ul>
  </TabPanel>
  <TabPanel tab="roles" class="pt-4">
    <p class="mb-4 max-w-prose text-muted">{{ t('team.rolesText') }}</p>
    <LoadingSpinner v-if="state === 'loading'" />
    <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="loadRest">{{ t('error.retry') }}</AppButton></EmptyState>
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
  <TabPanel tab="times" class="pt-4"><TimesList v-if="tab === 'times'" /></TabPanel>
  <TabPanel tab="attributes" class="pt-4"><AttributesTags v-if="tab === 'attributes'" /></TabPanel>
  <TabPanel tab="tickets" class="pt-4"><TicketsPage v-if="tab === 'tickets'" /></TabPanel>
  <TabPanel tab="privacy" class="pt-4"><PrivacySettings v-if="tab === 'privacy'" /></TabPanel>
  <TabPanel tab="log" class="pt-4"><LogList v-if="tab === 'log'" /></TabPanel>
  <TabPanel tab="widget" class="pt-4"><WidgetSettings v-if="tab === 'widget'" /></TabPanel>
  <PersonForm v-model:open="editingPerson" :person="person" :roles="roles" @saved="changed" />
  <TeamForm v-model:open="editingTeam" :team="team" @saved="changed" />
  <ConfirmDialog v-model:open="deletingTeam" :title="t('team.deleteTeamTitle')" :text="t('team.deleteTeamText', { name: team?.name ?? '' })" :action="t('action.delete')" :act="removeTeam" @done="changed" />
  <RoleForm v-model:open="editingRole" :role="role" @saved="changed" />
  <ConfirmDialog v-model:open="deleting" :title="t('team.deleteTitle')" :text="t('team.deleteText', { name: role?.name ?? '' })" :action="t('action.delete')" :act="remove" @done="changed" />
</template>
