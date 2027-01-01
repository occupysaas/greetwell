<script setup lang="ts">
import { ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { nameOf, showTime } from '../contacts/text'
import AppButton from '../ui/AppButton.vue'
import ConfirmDialog from '../ui/ConfirmDialog.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'

const { t } = useI18n()
const list = shallowRef<Schemas['WidgetNetworks']>()
const failed = ref(false)
let latest = 0
async function load() {
  const request = ++latest
  failed.value = false
  list.value = undefined
  const { data } = await api.GET('/api/greetwell/1/widget/networks').catch(() => ({ data: undefined }))
  if (request !== latest) return
  list.value = data
  failed.value = !data
}
void load()

const chosen = ref('')
const lifting = ref(false)
const lift = () => api.DELETE('/api/greetwell/1/widget/networks/{id}', { params: { path: { id: chosen.value } } })
</script>

<template>
  <section class="space-y-2 border-t border-hair px-2 py-4">
    <h3 class="text-base font-bold">{{ t('widget.networks') }}</h3>
    <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
    <LoadingSpinner v-else-if="!list" />
    <template v-else>
      <p v-if="list.hidden" class="wrap-anywhere">{{ t('widget.proxyHidden') }}</p>
      <p v-if="!list.networks.length" class="text-sm text-muted">{{ t('widget.noNetworks') }}</p>
      <ul v-else class="divide-y divide-hair" :aria-label="t('widget.networks')">
        <li v-for="group in list.networks" :key="group.id" class="flex flex-wrap items-center gap-2 py-2">
          <ul class="min-w-0 grow basis-60 space-y-2">
            <li v-for="(block, index) in group.blocks" :key="index" class="wrap-anywhere">
              <RouterLink v-if="block.contact" :to="`/contacts?contact=${block.contact.id}`" class="inline-block min-h-6 font-bold underline"><bdi>{{ nameOf(block.contact) }}</bdi></RouterLink>
              <span v-else>{{ t('widget.deletedContact') }}</span>
              <p class="text-sm text-muted"><bdi>{{ block.by ?? t('contacts.formerOwner') }}</bdi> · {{ t('widget.blockUntil', { date: showTime(block.until) }) }}</p>
            </li>
          </ul>
          <AppButton @click="chosen = group.id; lifting = true">{{ t('widget.lift') }}</AppButton>
        </li>
      </ul>
    </template>
    <ConfirmDialog v-model:open="lifting" :title="t('widget.liftQuestion')" :text="t('widget.liftEffect')" :action="t('widget.lift')" :act="lift" @done="load" />
  </section>
</template>
