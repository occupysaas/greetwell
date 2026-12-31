<script setup lang="ts">
import { computed, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useDelayed } from '../contacts/delayed'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import MessageText from '../inbox/MessageText'
import CheckBox from '../ui/CheckBox.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import ListPager from '../ui/ListPager.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import PageHeader from '../ui/PageHeader.vue'
import SelectInput from '../ui/SelectInput.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import TextInput from '../ui/TextInput.vue'
import { useCursorList } from '../ui/cursorList'
import { useTabs } from '../ui/tabs'
import ArticleDialog from './ArticleDialog.vue'
import CollectionForm from './CollectionForm.vue'

type Article = Schemas['HelpArticle']
type Collection = Schemas['HelpCollection']
type Center = Schemas['HelpCenterSettings']

const { t } = useI18n()
const session = useSessionStore()
const mayWrite = computed(() => session.may('write_help_center'))

const tab = ref('articles')
useTabs(() => {
  const items = [
    { key: 'articles', label: t('help.tabArticles') },
    { key: 'collections', label: t('help.tabCollections') },
  ]
  if (mayWrite.value) items.push({ key: 'settings', label: t('help.tabSettings') })
  return items
}, tab)

const center = shallowRef<Center>()
const collections = shallowRef<Collection[]>([])
const loading = ref(true)
const failed = ref(false)
const busyAction = ref(false)
const actionFailed = ref(false)

const typed = ref('')
const query = useDelayed(typed)
const stateFilter = ref('')
const collectionFilter = ref('')

const editingArticle = ref(false)
const chosenArticle = shallowRef<Article>()
const viewingArticle = ref(false)
const deletingArticle = ref(false)

const editingCollection = ref(false)
const chosenCollection = shallowRef<Collection>()
const deletingCollection = ref(false)

const settings = reactive({ displayName: '', websiteTurnedOn: true })
const settingsSaving = ref(false)
const settingsSaved = ref(false)
const settingsError = ref('')

const stateOptions = computed(() => [
  { value: '', label: t('help.stateAll') },
  { value: 'published', label: t('help.statePublished') },
  { value: 'draft', label: t('help.stateDraft') },
])

const collectionFilterOptions = computed(() => [
  { value: '', label: t('help.allCollections') },
  { value: 'none', label: t('help.uncategorized') },
  ...collections.value.map((c) => ({ value: c.id, label: c.name })),
])

async function loadCenterAndCollections() {
  const [cRes, listRes] = await Promise.all([
    api.GET('/api/greetwell/1/help/center'),
    api.GET('/api/greetwell/1/help/collections'),
  ])
  if (cRes.data) {
    center.value = cRes.data
    settings.displayName = cRes.data.displayName
    settings.websiteTurnedOn = cRes.data.websiteTurnedOn
  }
  if (listRes.data) {
    collections.value = listRes.data.collections
  }
  return Boolean(cRes.data && listRes.data)
}

const list = useCursorList<Article>(async (cursor) => {
  const params: Record<string, string> = {}
  if (cursor) params.cursor = cursor
  if (query.value.trim()) params.q = query.value.trim()
  if (mayWrite.value && (stateFilter.value === 'draft' || stateFilter.value === 'published')) {
    params.state = stateFilter.value
  }
  if (collectionFilter.value) params.collectionId = collectionFilter.value
  const { data } = await api.GET('/api/greetwell/1/help/articles', { params: { query: params } })
  return data && { results: data.articles, _links: { next: data.next ?? undefined } }
})

async function reloadAll() {
  loading.value = true
  failed.value = false
  try {
    const [ok] = await Promise.all([loadCenterAndCollections(), list.reload()])
    failed.value = !ok
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}

watch([query, stateFilter, collectionFilter], () => {
  void list.restart()
})

/** Does one change after another, and says so if it fails. */
async function change(act: () => Promise<{ error?: unknown }>) {
  if (!mayWrite.value || busyAction.value) return
  busyAction.value = true
  actionFailed.value = !!(await act().catch((error: unknown) => ({ error: error ?? true }))).error
  busyAction.value = false
}

onMounted(() => {
  void reloadAll()
})

function openArticle(article?: Article) {
  chosenArticle.value = article
  if (mayWrite.value) {
    editingArticle.value = true
  } else if (article) {
    viewingArticle.value = true
  }
}

function askDeleteArticle(article: Article) {
  chosenArticle.value = article
  deletingArticle.value = true
}

const removeArticle = () =>
  api.DELETE('/api/greetwell/1/help/articles/{id}', { params: { path: { id: chosenArticle.value!.id } } })

async function togglePublish(article: Article) {
  // Only the state: someone else can have changed the text since it was loaded.
  await change(() => api.PUT('/api/greetwell/1/help/articles/{id}', {
    params: { path: { id: article.id } },
    body: { title: article.title, state: article.state === 'published' ? 'draft' : 'published' },
  }))
  await Promise.all([list.refresh(), loadCenterAndCollections()])
}

/** The ids with the one at `index` moved by `delta`. */
function moved(all: { id: string }[], index: number, delta: number) {
  const ids = all.map((x) => x.id)
  ids.splice(index + delta, 0, ...ids.splice(index, 1))
  return ids
}

async function moveArticle(index: number, delta: number) {
  await change(() => api.PUT('/api/greetwell/1/help/articles/order', { body: { ids: moved(list.items, index, delta) } }))
  await list.refresh()
}

function openCollection(collection?: Collection) {
  chosenCollection.value = collection
  editingCollection.value = true
}

function askDeleteCollection(collection: Collection) {
  chosenCollection.value = collection
  deletingCollection.value = true
}

const removeCollection = () =>
  api.DELETE('/api/greetwell/1/help/collections/{id}', { params: { path: { id: chosenCollection.value!.id } } })

async function moveCollection(index: number, delta: number) {
  await change(() => api.PUT('/api/greetwell/1/help/collections/order', { body: { ids: moved(collections.value, index, delta) } }))
  await loadCenterAndCollections()
}

async function saveSettings() {
  if (!mayWrite.value || settingsSaving.value) return
  settingsError.value = settings.displayName.trim() ? '' : t('help.siteNameMissing')
  if (settingsError.value) return
  settingsSaving.value = true
  settingsSaved.value = false
  const res = await api.PUT('/api/greetwell/1/help/center', {
    body: { displayName: settings.displayName.trim(), websiteTurnedOn: settings.websiteTurnedOn },
  })
  settingsSaving.value = false
  if (res.data) {
    center.value = res.data
    settingsSaved.value = true
  } else {
    settingsError.value = t('error.connection')
  }
}
</script>

<template>
  <PageHeader :title="t('nav.help')">
    <a
      v-if="center?.websiteTurnedOn"
      href="/help/"
      target="_blank"
      rel="noopener noreferrer"
      class="inline-flex min-h-11 items-center border-2 border-rule px-4 font-bold hover:bg-tag"
    >
      {{ t('help.openSite') }}
    </a>
    <AppButton v-if="mayWrite && tab === 'articles'" variant="primary" @click="openArticle()">{{ t('help.addArticle') }}</AppButton>
    <AppButton v-if="mayWrite && tab === 'collections'" variant="primary" @click="openCollection()">{{ t('help.addCollection') }}</AppButton>
  </PageHeader>

  <TabList :label="t('nav.help')" />

  <LoadingSpinner v-if="loading" />
  <EmptyState v-else-if="failed" :title="t('error.title')" :text="t('error.text')">
    <AppButton @click="reloadAll">{{ t('error.retry') }}</AppButton>
  </EmptyState>
  <template v-else>
    <p v-if="actionFailed" role="alert" class="mt-4 font-bold text-accent">{{ t('error.text') }}</p>
    <TabPanel tab="articles" class="pt-4">
      <form role="search" class="mb-4" @submit.prevent>
        <FormRow>
          <FormField :label="t('help.findArticles')">
            <TextInput v-model="typed" type="search" autocomplete="off" maxlength="100" />
          </FormField>
          <FormField :label="t('help.collection')">
            <SelectInput v-model="collectionFilter" :options="collectionFilterOptions" />
          </FormField>
          <FormField v-if="mayWrite" :label="t('help.state')">
            <SelectInput v-model="stateFilter" :options="stateOptions" />
          </FormField>
        </FormRow>
      </form>

      <LoadingSpinner v-if="list.state === 'loading'" />
      <EmptyState v-else-if="list.state === 'failed'" :title="t('error.title')" :text="t('error.text')">
        <AppButton @click="list.reload()">{{ t('error.retry') }}</AppButton>
      </EmptyState>
      <EmptyState v-else-if="list.items.length === 0" :title="t('help.noArticles')" :text="mayWrite ? t('help.noArticlesWrite') : t('help.noArticlesRead')">
        <AppButton v-if="mayWrite" variant="primary" @click="openArticle()">{{ t('help.addArticle') }}</AppButton>
      </EmptyState>

      <ul v-else class="divide-y divide-hair border-t border-b border-hair">
        <li v-for="(article, index) in list.items" :key="article.id" class="flex flex-wrap items-center justify-between gap-3 py-3">
          <div class="min-w-0 grow">
            <div class="flex flex-wrap items-center gap-2">
              <button type="button" class="min-h-11 text-start font-bold underline decoration-hair hover:decoration-accent" dir="auto" @click="openArticle(article)">
                {{ article.title }}
              </button>
              <span
                class="border px-2 py-0.5 text-xs font-bold uppercase"
                :class="article.state === 'published' ? 'border-selected-rule bg-selected text-selected-ink' : 'border-hair bg-tag text-muted'"
              >
                {{ article.state === 'published' ? t('help.statePublished') : t('help.stateDraft') }}
              </span>
              <span v-if="article.collectionName" class="text-sm text-muted" dir="auto">{{ article.collectionName }}</span>
            </div>
            <p v-if="article.description" class="text-sm text-muted" dir="auto">{{ article.description }}</p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <a
              v-if="article.state === 'published' && center?.websiteTurnedOn"
              :href="`/help/articles/${article.slug}`"
              target="_blank"
              rel="noopener noreferrer"
              class="inline-flex min-h-11 items-center border-2 border-hair px-3 text-sm font-bold hover:bg-tag"
            >
              {{ t('help.viewPublic') }}
            </a>
            <template v-if="mayWrite">
              <AppButton :disabled="index === 0 || busyAction" :aria-label="t('help.moveUpNamed', { name: article.title })" @click="moveArticle(index, -1)">↑</AppButton>
              <AppButton :disabled="index === list.items.length - 1 || busyAction" :aria-label="t('help.moveDownNamed', { name: article.title })" @click="moveArticle(index, 1)">↓</AppButton>
              <AppButton :disabled="busyAction" @click="togglePublish(article)">
                {{ article.state === 'published' ? t('help.unpublish') : t('help.publish') }}
              </AppButton>
              <AppButton @click="openArticle(article)">{{ t('action.edit') }}</AppButton>
              <AppButton variant="danger" @click="askDeleteArticle(article)">{{ t('action.delete') }}</AppButton>
            </template>
          </div>
        </li>
      </ul>
      <ListPager :list="list" />
    </TabPanel>

    <TabPanel tab="collections" class="pt-4">
      <EmptyState v-if="collections.length === 0" :title="t('help.noCollections')" :text="mayWrite ? t('help.noCollectionsWrite') : t('help.noCollectionsRead')">
        <AppButton v-if="mayWrite" variant="primary" @click="openCollection()">{{ t('help.addCollection') }}</AppButton>
      </EmptyState>
      <ul v-else class="divide-y divide-hair border-t border-b border-hair">
        <li v-for="(coll, index) in collections" :key="coll.id" class="flex flex-wrap items-center justify-between gap-3 py-3">
          <div class="min-w-0 grow">
            <p class="font-bold" dir="auto">{{ coll.name }}</p>
            <p v-if="coll.description" class="text-sm text-muted" dir="auto">{{ coll.description }}</p>
            <p class="text-xs text-muted">{{ t('help.collectionCounts', { published: coll.publishedCount, total: coll.articleCount }) }}</p>
          </div>
          <div v-if="mayWrite" class="flex flex-wrap items-center gap-2">
            <AppButton :disabled="index === 0 || busyAction" :aria-label="t('help.moveUpNamed', { name: coll.name })" @click="moveCollection(index, -1)">↑</AppButton>
            <AppButton :disabled="index === collections.length - 1 || busyAction" :aria-label="t('help.moveDownNamed', { name: coll.name })" @click="moveCollection(index, 1)">↓</AppButton>
            <AppButton @click="openCollection(coll)">{{ t('action.edit') }}</AppButton>
            <AppButton variant="danger" @click="askDeleteCollection(coll)">{{ t('action.delete') }}</AppButton>
          </div>
        </li>
      </ul>
    </TabPanel>

    <TabPanel v-if="mayWrite" tab="settings" class="max-w-xl pt-4">
      <form class="grid gap-4" novalidate @submit.prevent="saveSettings">
        <FormField :label="t('help.siteName')" :error="settingsError">
          <TextInput v-model="settings.displayName" autocomplete="off" maxlength="255" dir="auto" />
        </FormField>
        <CheckBox v-model="settings.websiteTurnedOn" :label="t('help.websiteTurnedOn')" :hint="t('help.websiteTurnedOnHint')" />
        <div class="flex items-center gap-3">
          <AppButton type="submit" variant="primary" :aria-busy="settingsSaving">
            {{ settingsSaving ? t('state.loading') : t('action.save') }}
          </AppButton>
          <p v-if="settingsSaved" role="status" class="font-bold text-selected-ink">{{ t('help.settingsSaved') }}</p>
        </div>
      </form>
    </TabPanel>
  </template>

  <ArticleDialog v-if="mayWrite" v-model:open="editingArticle" :article="chosenArticle" :collections="collections" @saved="reloadAll" />
  <CollectionForm v-if="mayWrite" v-model:open="editingCollection" :collection="chosenCollection" :collections="collections" @saved="reloadAll" />

  <AppDialog v-model:open="viewingArticle" large :title="chosenArticle?.title ?? ''">
    <template #title><bdi>{{ chosenArticle?.title }}</bdi></template>
    <p v-if="chosenArticle?.description" class="mb-4 text-muted" dir="auto">{{ chosenArticle.description }}</p>
    <MessageText :html="chosenArticle?.bodyHtml ?? ''" />
  </AppDialog>

  <ConfirmDialog
    v-model:open="deletingArticle"
    :title="t('help.deleteArticleTitle')"
    :text="t('team.deleteText', { name: chosenArticle?.title ?? '' })"
    :action="t('action.delete')"
    :act="removeArticle"
    @done="reloadAll"
  />
  <ConfirmDialog
    v-model:open="deletingCollection"
    :title="t('help.deleteCollectionTitle')"
    :text="t('team.deleteText', { name: chosenCollection?.name ?? '' })"
    :action="t('action.delete')"
    :act="removeCollection"
    @done="reloadAll"
  />
</template>
