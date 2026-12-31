<script setup lang="ts">
import { computed, onMounted, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import FormDialog from '../ui/FormDialog.vue'
import FormField from '../ui/FormField.vue'
import FormRow from '../ui/FormRow.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import SelectInput from '../ui/SelectInput.vue'
import TextInput from '../ui/TextInput.vue'

// Administrator management for custom data attributes and workspace tags.
const { t } = useI18n()

const attrs = shallowRef<Schemas['data_attribute'][]>([])
const tags = shallowRef<Schemas['TagSummary'][]>([])
const state = ref<'loading' | 'failed' | 'done'>('loading')

async function load() {
  const replies = await Promise.all([
    api.GET('/data_attributes', { params: { query: { include_archived: true } } }),
    api.GET('/api/greetwell/1/tags'),
  ]).catch(() => undefined)
  if (!replies?.[0].data || !replies[1].data) {
    state.value = 'failed'
    return
  }
  attrs.value = (replies[0].data.data ?? []).filter((a) => a.custom)
  tags.value = replies[1].data.tags
  state.value = 'done'
}
onMounted(load)

// Custom attribute form
const editingAttr = ref(false)
const attr = shallowRef<Schemas['data_attribute']>()
const attrName = ref('')
const attrModel = ref('contact')
const attrType = ref('string')
const attrDesc = ref('')
const attrOptions = ref('')
const attrNameProblem = ref('')
const attrOptionsProblem = ref('')
const attrInitial = ref('')
const attrSnapshot = () => JSON.stringify([attrName.value.trim(), attrModel.value, attrType.value, attrDesc.value.trim(), attrOptions.value.trim()])
const attrDirty = computed(() => attrSnapshot() !== attrInitial.value)

function openAttr(one?: Schemas['data_attribute']) {
  attr.value = one
  attrName.value = one?.name ?? ''
  attrModel.value = (one?.model as 'contact' | 'company' | 'conversation') ?? 'contact'
  attrType.value = one?.options?.length ? 'options' : ((one?.data_type as typeof attrType.value) ?? 'string')
  attrDesc.value = one?.description ?? ''
  attrOptions.value = (one?.options ?? []).join(', ')
  attrNameProblem.value = ''
  attrOptionsProblem.value = ''
  attrInitial.value = attrSnapshot()
  editingAttr.value = true
}

function saveAttr() {
  attrNameProblem.value = ''
  attrOptionsProblem.value = ''
  if (!attr.value) {
    const clean = attrName.value.trim()
    if (!/^[a-zA-Z0-9_-]{1,100}$/.test(clean)) {
      attrNameProblem.value = t('c2.attrNameWrong')
      return
    }
    const opts = attrOptions.value.split(',').map((s) => s.trim()).filter(Boolean)
    if (attrType.value === 'options' && !opts.length) {
      attrOptionsProblem.value = t('c2.optionsMissing')
      return
    }
    const body = {
      name: clean,
      model: attrModel.value,
      data_type: attrType.value,
      ...(attrDesc.value.trim() && { description: attrDesc.value.trim() }),
      ...(attrType.value === 'options' && { options: opts.map((value) => ({ value })) }),
    }
    return api.POST('/data_attributes', { body: body as unknown as Schemas['create_data_attribute_request'] })
  }
  const opts = attrOptions.value.split(',').map((s) => s.trim()).filter(Boolean)
  const body = {
    description: attrDesc.value.trim(),
    ...(attr.value.data_type === 'string' && opts.length ? { options: opts.map((value) => ({ value })) } : {}),
  }
  return api.PUT('/data_attributes/{data_attribute_id}', {
    params: { path: { data_attribute_id: attr.value.id! } },
    body: body as unknown as Schemas['update_data_attribute_request'],
  })
}

function attrRefused(status: number) {
  if (status === 409) {
    attrNameProblem.value = t('c2.attrExists')
    return true
  }
  if (status === 400) {
    if (attr.value) attrOptionsProblem.value = t('c2.optionsMissing')
    else attrNameProblem.value = t('c2.attrNameWrong')
    return true
  }
  return false
}

async function toggleArchive(one: Schemas['data_attribute']) {
  const reply = await api.PUT('/data_attributes/{data_attribute_id}', {
    params: { path: { data_attribute_id: one.id! } },
    body: { archived: !one.archived } as unknown as Schemas['update_data_attribute_request'],
  }).catch(() => undefined)
  if (reply?.data) await load()
}

// Tag form
const editingTag = ref(false)
const deletingTag = ref(false)
const tag = shallowRef<Schemas['TagSummary']>()
const tagName = ref('')
const tagInitial = ref('')
const tagProblem = ref('')
const tagDirty = computed(() => tagName.value.trim() !== tagInitial.value)

function openTag(one?: Schemas['TagSummary']) {
  tag.value = one
  tagName.value = one?.name ?? ''
  tagInitial.value = tagName.value.trim()
  tagProblem.value = ''
  editingTag.value = true
}

function saveTag() {
  tagProblem.value = ''
  const clean = tagName.value.trim()
  if (!clean) {
    tagProblem.value = t('c2.tagNameMissing')
    return
  }
  return api.POST('/tags', {
    body: (tag.value ? { id: tag.value.id, name: clean } : { name: clean }) as Schemas['create_or_update_tag_request'],
  })
}

const removeTag = () => api.DELETE('/tags/{tag_id}', { params: { path: { tag_id: tag.value!.id } } })
</script>

<template>
  <LoadingSpinner v-if="state === 'loading'" />
  <EmptyState v-else-if="state === 'failed'" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <div v-else class="grid gap-8">
    <section>
      <div class="mb-3 flex flex-wrap items-center gap-3">
        <h2 class="grow font-bold">{{ t('c2.attributesTitle') }}</h2>
        <AppButton variant="primary" @click="openAttr()">{{ t('c2.addAttribute') }}</AppButton>
      </div>
      <EmptyState v-if="!attrs.length" quiet :title="t('c2.noAttributes')" :text="t('c2.noAttributesText')" />
      <ul v-else class="divide-y divide-hair border-y border-hair">
        <li v-for="a in attrs" :key="a.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-2 py-2">
          <div class="min-w-0 grow">
            <p class="font-bold wrap-anywhere"><bdi>{{ a.name }}</bdi></p>
            <p class="text-muted">{{ t(`c2.model.${a.model}`) }} · {{ t(`c2.type.${a.data_type}`) }}<template v-if="a.description"> · <bdi>{{ a.description }}</bdi></template></p>
          </div>
          <span v-if="a.archived" class="rounded bg-tag px-2 py-0.5 text-sm">{{ t('contacts.archived') }}</span>
          <AppButton :aria-label="`${t('action.edit')}: ${a.name}`" @click="openAttr(a)">{{ t('action.edit') }}</AppButton>
          <AppButton @click="toggleArchive(a)">{{ a.archived ? t('contacts.restore') : t('contacts.archive') }}</AppButton>
        </li>
      </ul>
    </section>

    <section>
      <div class="mb-3 flex flex-wrap items-center gap-3">
        <h2 class="grow font-bold">{{ t('c2.tagsTitle') }}</h2>
        <AppButton variant="primary" @click="openTag()">{{ t('c2.addTag') }}</AppButton>
      </div>
      <EmptyState v-if="!tags.length" quiet :title="t('c2.noTags')" :text="t('c2.noTagsText')" />
      <ul v-else class="divide-y divide-hair border-y border-hair">
        <li v-for="one in tags" :key="one.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 px-2 py-2">
          <div class="min-w-0 grow">
            <p class="font-bold wrap-anywhere"><bdi>{{ one.name }}</bdi></p>
            <p class="text-muted">{{ t('c2.tagCounts', { contacts: one.contacts, companies: one.companies, conversations: one.conversations }) }}</p>
          </div>
          <AppButton :aria-label="`${t('action.edit')}: ${one.name}`" @click="openTag(one)">{{ t('action.edit') }}</AppButton>
          <AppButton variant="danger" :aria-label="`${t('action.delete')}: ${one.name}`" @click="tag = one; deletingTag = true">{{ t('action.delete') }}</AppButton>
        </li>
      </ul>
    </section>

    <FormDialog v-model:open="editingAttr" :title="attr ? t('c2.editAttribute') : t('c2.addAttribute')" :dirty="attrDirty" :save="saveAttr" :refused="attrRefused" @saved="load">
      <FormRow>
        <FormField v-if="!attr" :label="t('contacts.name')" :error="attrNameProblem"><TextInput v-model="attrName" autocomplete="off" dir="ltr" /></FormField>
        <FormField v-if="!attr" :label="t('c2.modelLabel')">
          <SelectInput v-model="attrModel" :options="[{ value: 'contact', label: t('c2.model.contact') }, { value: 'company', label: t('c2.model.company') }, { value: 'conversation', label: t('c2.model.conversation') }]" />
        </FormField>
        <FormField v-if="!attr" :label="t('c2.typeLabel')">
          <SelectInput v-model="attrType" :options="[{ value: 'string', label: t('c2.type.string') }, { value: 'integer', label: t('c2.type.integer') }, { value: 'float', label: t('c2.type.float') }, { value: 'boolean', label: t('c2.type.boolean') }, { value: 'date', label: t('c2.type.date') }, { value: 'options', label: t('c2.type.options') }]" />
        </FormField>
        <FormField :label="t('c2.description')"><TextInput v-model="attrDesc" autocomplete="off" dir="auto" /></FormField>
        <FormField v-if="attrType === 'options' || (attr && attr.data_type === 'string')" :label="t('c2.optionsLabel')" :hint="t('c2.optionsHint')" :error="attrOptionsProblem"><TextInput v-model="attrOptions" autocomplete="off" dir="auto" /></FormField>
      </FormRow>
    </FormDialog>

    <FormDialog v-model:open="editingTag" :title="tag ? t('c2.editTag') : t('c2.addTag')" :dirty="tagDirty" :save="saveTag" :refused="(s) => { if (s === 409) tagProblem = t('c2.tagExists'); return s === 409 }" @saved="load">
      <FormField :label="t('contacts.name')" :error="tagProblem"><TextInput v-model="tagName" autocomplete="off" dir="auto" /></FormField>
    </FormDialog>

    <ConfirmDialog v-model:open="deletingTag" :title="t('c2.deleteTagTitle')" :text="t('c2.deleteTagText', { name: tag?.name ?? '' })" :action="t('action.delete')" :act="removeTag" @done="load" />
  </div>
</template>
