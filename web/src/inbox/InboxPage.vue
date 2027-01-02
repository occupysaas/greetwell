<script setup lang="ts">
import { computed, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { api, type Schemas } from '../api/client'
import { withoutAsking } from '../app/unsaved'
import { useTeammates } from '../contacts/choices'
import { useLive } from '../live/useLive'
import { useDelayed } from '../contacts/delayed'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import ChoiceMenu from '../ui/ChoiceMenu.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import { useTabs } from '../ui/tabs'
import { useTickets } from '../tickets/tickets'
import ConversationView from './ConversationView.vue'
import InboxList from './InboxList.vue'
import KeysDialog from './KeysDialog.vue'
import SearchFilters from './SearchFilters.vue'
import ViewForm from './ViewForm.vue'
import { readFilter, sameFilter, sorts, standard, states, ticketFilter, writeFilter, type Filter } from './filter'
import { useKeys } from './keys'
import { everything, isNarrowed, readSearch, writeSearch, type Search } from './search'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

useTickets()
const me = ref('')
const failed = ref(false)
async function identify() {
  failed.value = false
  const { data } = await api.GET('/me').catch(() => ({ data: undefined }))
  me.value = data?.id ?? ''
  failed.value = !data
}
void identify()
const admins = useTeammates()
const teammates = computed(() => admins.value.map((a) => ({ value: a!.id!, label: a!.name! })))
const allTeams = shallowRef<{ value: string; label: string }[]>([])
void api.GET('/teams').then(({ data }) => (allTeams.value = (data?.teams ?? []).map((one) => ({ value: one.id!, label: one.name! })))).catch(() => {})

const views = shallowRef<Schemas['InboxViews']>()
async function count() {
  const { data } = await api.GET('/api/greetwell/1/inbox-views').catch(() => ({ data: undefined }))
  if (data) views.value = data
}
void count()
useLive((change) => change.kind === 'conversation', count)

const filter = computed(() => readFilter(route.query))
const show = (to: Filter) => router.push({ path: '/inbox', query: writeFilter(to) })

const search = computed(() => readSearch(route.query))
/** The address of the list that is shown. */
const place = computed(() => (search.value ? writeSearch(search.value) : writeFilter(filter.value)))
const text = ref(search.value?.q ?? '')
const settled = useDelayed(text)
// Without words, the view from before comes back.
let before = search.value ? standard : filter.value
const narrowing = ref(!!search.value && isNarrowed(search.value))
// What this page searched for itself. The field may have more by the time the address changes.
let asked = text.value
function look(to: Search) {
  asked = to.q
  const query = to.q ? writeSearch(to) : writeFilter(before)
  // One step back leaves the search, not each letter of it.
  return search.value ? router.replace({ path: '/inbox', query }) : router.push({ path: '/inbox', query })
}
const startingSearch = () => search.value ?? { ...everything, ...ticketFilter(filter.value) }
watch(settled, (q) => {
  if (q !== (search.value?.q ?? '')) void look({ ...startingSearch(), q })
})
watch(search, (now) => {
  if (!now) before = filter.value
  const q = now?.q ?? ''
  if (q !== asked) text.value = asked = q
  if (now && isNarrowed(now)) narrowing.value = true
})
const results = useTemplateRef('results')
/** Enter goes from the words to what was found. */
async function enter() {
  const q = text.value.trim()
  if (!q) return
  if (q !== search.value?.q) await look({ ...startingSearch(), q })
  await results.value?.enter()
}
const goToSearch = () => document.querySelector<HTMLInputElement>('main input[type=search]')?.focus()
type View = { key: string; label: string; open?: number; filter: Filter; saved?: Schemas['InboxView'] }
const all = computed<View[]>(() => {
  const v = views.value
  const one = (key: string, label: string, open: number | undefined, part: Partial<Filter>): View => ({ key, label, open, filter: { ...standard, assignee: 'any', ...part } })
  return [
    one('mine', t('inbox.mine'), v?.mine, { assignee: 'me' }),
    one('mentions', t('mentions.title'), v && v.mentions.open + v.mentions.snoozed + v.mentions.closed, { mentioned: true }),
    one('teams', t('inbox.myTeams'), v?.myTeams, { team: 'mine' }),
    ...(v?.teams ?? []).map((team) => one(`team-${team.id}`, team.name, team.open, { team: team.id })),
    one('unassigned', t('inbox.unassigned'), v?.unassigned, { assignee: 'none' }),
    one('all', t('inbox.all'), v?.all, {}),
    ...(v?.tags ?? []).map((tg) => one(`tag-${tg.id}`, `#${tg.name}`, tg.open, { tag: tg.id })),
    ...(v?.saved ?? []).map((saved) => ({ key: `saved-${saved.id}`, label: saved.name, open: saved.open, filter: { ...ticketFilter(saved), state: saved.state, assignee: saved.assignee, team: saved.team, sort: saved.sort }, saved })),
  ]
})
/** The saved view that is shown, or else the standard one with this person and team. */
const current = computed(() => search.value ? undefined : all.value.find((v) => v.saved && sameFilter(v.filter, filter.value))
  ?? all.value.find((v) => !v.saved && v.filter.assignee === filter.value.assignee && v.filter.team === filter.value.team && !v.filter.mentioned === !filter.value.mentioned && (v.filter.tag ?? '') === (filter.value.tag ?? '')))
const chosen = computed({
  get: () => current.value?.key ?? '',
  set: (key) => {
    const view = all.value.find((v) => v.key === key)
    if (view) void show(view.filter)
  },
})
const label = (v: View) => (v.open === undefined ? v.label : `${v.label} (${v.open})`)
const tab = computed({ get: () => filter.value.state as string, set: (state) => void show({ ...filter.value, state: state as Filter['state'] }) })
useTabs(() => states.map((key) => {
  // In the other views the number is always about the open ones.
  const unseen = filter.value.mentioned && views.value?.mentions[key]
  return { key, label: unseen ? `${t(`inbox.${key}`)} (${unseen})` : t(`inbox.${key}`) }
}), tab)
const sort = computed({ get: () => filter.value.sort as string, set: (to) => void show({ ...filter.value, sort: to as Filter['sort'] }) })

const editing = ref(false)
const edited = shallowRef<Schemas['InboxView']>()
const deleting = ref(false)
const helping = ref(false)
const actions = computed(() => [
  ...(filter.value.mentioned || search.value ? [] : [{ value: 'save', label: t('inbox.saveView') }]),
  ...(current.value?.saved ? [{ value: 'edit', label: t('inbox.editView') }, { value: 'delete', label: t('inbox.deleteView') }] : []),
  { value: 'keys', label: t('keys.title') },
])
function act(action: string) {
  if (action === 'keys') helping.value = true
  else {
    edited.value = action === 'save' ? undefined : current.value?.saved
    if (action === 'delete') deleting.value = true
    else editing.value = true
  }
}
const removeView = () => api.DELETE('/api/greetwell/1/inbox-views/{id}', { params: { path: { id: edited.value!.id } } })
async function saved(to: Filter) {
  await count()
  void show(to)
}

const list = useTemplateRef('list')
const shownList = () => results.value ?? list.value?.[0]
const part = computed(() => (typeof route.query.part === 'string' ? route.query.part : undefined))
const id = computed(() => (typeof route.query.conversation === 'string' && /^[1-9]\d{0,17}$/.test(route.query.conversation) ? route.query.conversation : ''))
// The dialog has asked before it closes.
const close = () => withoutAsking(() => router.push({ path: '/inbox', query: place.value }))
const open = computed({ get: () => !!id.value, set: (yes) => void (yes || close()) })
const title = ref('')
const dirty = ref(false)
watch(id, () => {
  title.value = ''
  dirty.value = false
})
function step(by: 1 | -1) {
  const to = dirty.value ? undefined : shownList()?.beside(id.value, by)
  if (to) void router.replace({ path: '/inbox', query: { ...place.value, ...to } })
}
function gone() {
  void shownList()?.refresh()
  void close()
}
useKeys(0, { '/': goToSearch, j: () => shownList()?.move(1), k: () => shownList()?.move(-1), '?': () => (helping.value = true) })
</script>

<template>
  <PageHeader :title="t('nav.inbox')"><ChoiceMenu icon="more" :label="t('contacts.more')" :options="actions" @choose="act" /></PageHeader>
  <div class="grid gap-x-6 lg:grid-cols-[13rem_minmax(0,1fr)]">
    <nav :aria-label="t('inbox.views')" class="hidden lg:block">
      <ul class="grid gap-1">
        <li v-for="v in all" :key="v.key">
          <RouterLink :to="{ path: '/inbox', query: writeFilter(v.filter) }" :aria-current="v.key === current?.key ? 'page' : 'false'"
            class="flex min-h-11 items-center gap-2 border-s-4 border-transparent px-3 hover:bg-tag" :class="v.key === current?.key ? 'border-selected-rule bg-selected font-bold text-selected-ink' : ''">
            <bdi class="min-w-0 grow wrap-anywhere">{{ v.label }}</bdi><span v-if="v.open !== undefined">{{ v.open }}</span>
          </RouterLink>
        </li>
      </ul>
    </nav>
    <div class="min-w-0">
      <div role="search">
        <FormField :label="t('search.label')" :hint="t('search.hint')"><TextInput v-model="text" type="search" maxlength="200" autocomplete="off" dir="auto" enterkeyhint="search" @keydown.enter.prevent="!$event.isComposing && enter()" /></FormField>
        <template v-if="search">
          <AppButton class="mb-4" :aria-expanded="narrowing" @click="narrowing = !narrowing">{{ t('search.narrow') }}</AppButton>
          <SearchFilters v-if="narrowing" :search="search" :tickets="search" @tickets="look({ ...search!, ...$event })" :teammates="teammates" :teams="allTeams" @change="look" />
        </template>
      </div>
      <InboxList v-if="search" ref="results" :filter="filter" :search="search" />
      <template v-else>
        <div class="grid gap-x-4 sm:grid-cols-2">
          <div class="lg:hidden"><FormField :label="t('inbox.view')"><SelectInput v-model="chosen" :options="[...(current ? [] : [{ value: '', label: t('inbox.otherView') }]), ...all.map((v) => ({ value: v.key, label: label(v) }))]" /></FormField></div>
          <FormField :label="t('inbox.order')"><SelectInput v-model="sort" :options="sorts.map((value) => ({ value, label: t(`inbox.sort.${value}`) }))" /></FormField>
        </div>
        <SearchFilters collapsible :tickets="filter" @tickets="show({ ...filter, ...$event })" />
        <TabList :label="t('inbox.state')" />
        <TabPanel v-for="state in states" :key="state" :tab="state" class="pt-4"><InboxList v-if="filter.state === state" ref="list" :filter="filter" /></TabPanel>
      </template>
    </div>
  </div>
  <AppDialog v-model:open="open" large :title="title || t('inbox.conversation')" :dirty="dirty">
    <template #title><bdi>{{ title || t('inbox.conversation') }}</bdi></template>
    <ConversationView v-if="id && me" :id="id" :key="id" v-model:dirty="dirty" :me="me" :part="part" :teammates="teammates" :teams="allTeams" @name="title = $event" @gone="gone" @step="step" @help="helping = true" />
    <EmptyState v-else-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="identify">{{ t('error.retry') }}</AppButton></EmptyState>
    <LoadingSpinner v-else />
  </AppDialog>
  <ViewForm v-model:open="editing" :view="edited" :now="filter" :teammates="teammates" :teams="allTeams" @saved="saved" />
  <ConfirmDialog v-model:open="deleting" :title="t('inbox.deleteViewTitle')" :text="t('inbox.deleteViewText', { name: edited?.name ?? '' })" :action="t('action.delete')" :act="removeView" @done="saved(standard)" />
  <KeysDialog v-model:open="helping" />
</template>
