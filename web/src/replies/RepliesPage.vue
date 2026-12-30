<script setup lang="ts">
import { computed, ref, shallowRef, useTemplateRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { useDelayed } from '../contacts/delayed'
import { useSessionStore } from '../stores/session'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import FormField from '../ui/FormField.vue'
import PageHeader from '../ui/PageHeader.vue'
import TabList from '../ui/TabList.vue'
import TabPanel from '../ui/TabPanel.vue'
import TextInput from '../ui/TextInput.vue'
import { useTabs } from '../ui/tabs'
import ReplyList from './ReplyList.vue'
import SavedReplyForm from './SavedReplyForm.vue'

type Saved = Schemas['SavedReply']
const { t } = useI18n()
const session = useSessionStore()
const tab = ref<string>('shared')
useTabs(() => [{ key: 'shared', label: t('replies.shared') }, { key: 'private', label: t('replies.mine') }], tab)
const typed = ref('')
const search = useDelayed(typed)
const mayShare = computed(() => session.may('write_shared_replies'))

const shared = useTemplateRef('shared')
const mine = useTemplateRef('mine')
const reload = () => Promise.all([shared.value?.reload(), mine.value?.reload()])
const reply = shallowRef<Saved>()
const editing = ref(false)
const deleting = ref(false)
const showing = ref(false)
function edit(one?: Saved) {
  reply.value = one
  editing.value = true
}
function askDelete(one: Saved) {
  reply.value = one
  deleting.value = true
}
function show(one: Saved) {
  reply.value = one
  showing.value = true
}
/** Shows where it went. */
function saved(isShared: boolean) {
  tab.value = isShared ? 'shared' : 'private'
  void reload()
}
const remove = () => api.DELETE('/api/greetwell/1/saved-replies/{id}', { params: { path: { id: reply.value!.id } } })
</script>

<template>
  <PageHeader :title="t('nav.replies')"><AppButton v-if="tab === 'private' || mayShare" variant="primary" @click="edit()">{{ t('replies.add') }}</AppButton></PageHeader>
  <form role="search" class="max-w-xl" @submit.prevent>
    <FormField :label="t('replies.find')"><TextInput v-model="typed" type="search" autocomplete="off" maxlength="60" /></FormField>
  </form>
  <TabList :label="t('nav.replies')" />
  <TabPanel tab="shared" class="pt-4"><ReplyList ref="shared" kind="shared" :search="search" :may-change="mayShare" @edit="edit" @remove="askDelete" @show="show" /></TabPanel>
  <TabPanel tab="private" class="pt-4"><ReplyList ref="mine" kind="private" :search="search" may-change @edit="edit" @remove="askDelete" /></TabPanel>
  <SavedReplyForm v-model:open="editing" :reply="reply" :shared="tab === 'shared'" @saved="saved" />
  <AppDialog v-model:open="showing" :title="reply?.name ?? ''">
    <template #title><bdi>{{ reply?.name }}</bdi></template>
    <p dir="auto" class="whitespace-pre-wrap wrap-anywhere">{{ reply?.text }}</p>
  </AppDialog>
  <ConfirmDialog v-model:open="deleting" :title="t('replies.deleteTitle')" :text="t('team.deleteText', { name: reply?.name ?? '' })" :action="t('action.delete')" :act="remove" @done="reload" />
</template>
