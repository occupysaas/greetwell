<script setup lang="ts">
import { ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../contacts/text'
import AppButton from '../ui/AppButton.vue'
import AppDialog from '../ui/AppDialog.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'

const { t } = useI18n()
const secrets = shallowRef<Schemas['WidgetSecret'][]>()
const failed = ref(false)
const date = (at: string) => showTime(Date.parse(at) / 1000)
let latest = 0
async function load() {
  const request = ++latest
  failed.value = false
  secrets.value = undefined
  const { data } = await api.GET('/api/greetwell/1/widget/secrets').catch(() => ({ data: undefined }))
  if (request !== latest) return
  secrets.value = data?.secrets
  failed.value = !data
}
void load()

const creating = ref(false)
const busy = ref(false)
const problem = ref('')
const created = shallowRef<Schemas['CreatedWidgetSecret']>()
const copied = ref(false)
function close() {
  if (busy.value) return
  creating.value = false
  created.value = undefined
  copied.value = false
  problem.value = ''
}
async function create() {
  if (busy.value || created.value) return
  busy.value = true
  problem.value = ''
  const reply = await api.POST('/api/greetwell/1/widget/secrets').catch(() => undefined)
  busy.value = false
  if (reply?.data) created.value = reply.data
  else if (reply?.response.status === 409) problem.value = t('widget.secretLimit')
  else problem.value = t('error.connection')
  void load()
}
async function copy() {
  problem.value = ''
  copied.value = false
  const id = created.value!.id
  try {
    await navigator.clipboard.writeText(created.value!.secret)
    if (created.value?.id === id) copied.value = true
  } catch {
    if (created.value?.id === id) problem.value = t('widget.copyFailed')
  }
}

const chosen = ref('')
const removing = ref(false)
function askRemove(id: string) {
  chosen.value = id
  removing.value = true
}
const remove = () => api.DELETE('/api/greetwell/1/widget/secrets/{id}', { params: { path: { id: chosen.value } } })
</script>

<template>
  <section class="space-y-2 border-t border-hair px-2 py-4">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="min-w-0 grow basis-60">
        <h3 class="text-base font-bold">{{ t('widget.signedIn') }}</h3>
        <p class="text-sm text-muted">{{ t('widget.secretHint') }}</p>
        <p v-if="secrets && secrets.length >= 2" class="text-sm text-muted">{{ t('widget.secretLimit') }}</p>
      </div>
      <AppButton :disabled="!secrets || secrets.length >= 2" @click="creating = true">{{ t('widget.createSecret') }}</AppButton>
    </div>
    <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <LoadingSpinner v-else-if="!secrets" />
    <ul v-else-if="secrets.length" class="divide-y divide-hair" :aria-label="t('widget.signedIn')">
      <li v-for="row in secrets" :key="row.id" class="flex flex-wrap items-center gap-2 py-2">
        <div class="min-w-0 grow basis-60">
          <p class="font-bold">{{ t('widget.secretName', { id: row.id }) }}</p>
          <p class="text-sm text-muted">{{ t('widget.secretCreated', { date: date(row.createdAt) }) }}</p>
          <p class="text-sm text-muted">{{ row.usedAt ? t('widget.secretUsed', { date: date(row.usedAt) }) : t('widget.secretUnused') }}</p>
        </div>
        <AppButton variant="danger" :aria-label="`${t('action.delete')}: ${t('widget.secretName', { id: row.id })}`" @click="askRemove(row.id)">{{ t('action.delete') }}</AppButton>
      </li>
    </ul>

    <AppDialog :open="creating" :title="created ? t('widget.secretName', { id: created.id }) : t('widget.createSecret')" @update:open="close" @keydown.esc.prevent>
      <LoadingSpinner v-if="busy" />
      <template v-else-if="created">
        <p>{{ t('widget.secretOnce') }}</p>
        <div class="my-3 flex flex-wrap items-center gap-2">
          <code class="min-w-0 grow basis-60 rounded border border-hair bg-surface p-3 text-sm wrap-anywhere select-all" dir="ltr">{{ created.secret }}</code>
          <AppButton @click="copy">{{ copied ? t('widget.copied') : t('widget.copySecret') }}</AppButton>
        </div>
        <a class="font-bold underline" href="https://github.com/occupysaas/greetwell/blob/main/docs/widget-identity.md" target="_blank" rel="noopener noreferrer">{{ t('widget.secretGuide') }}</a>
      </template>
      <p v-else>{{ t('widget.secretOnce') }}</p>
      <p v-if="problem" role="alert" class="mt-2 font-bold text-accent">{{ problem }}</p>
      <template #footer>
        <AppButton v-if="created" variant="primary" @click="close">{{ t('widget.savedSecret') }}</AppButton>
        <template v-else>
          <AppButton :disabled="busy" @click="close">{{ t('action.cancel') }}</AppButton>
          <AppButton variant="primary" :disabled="busy || !secrets || secrets.length >= 2" @click="create">{{ t('widget.createSecret') }}</AppButton>
        </template>
      </template>
    </AppDialog>
    <ConfirmDialog v-model:open="removing" :title="t('widget.deleteSecret', { id: chosen })" :text="t('widget.deleteWarning')" :action="t('action.delete')" :act="remove" @done="load" @keydown.esc.prevent />
  </section>
</template>
