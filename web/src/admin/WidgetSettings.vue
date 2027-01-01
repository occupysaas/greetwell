<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { contrastInk, mutedInk } from '../../../widget/src/settings'
import { api, type Schemas } from '../api/client'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import BlockedNetworks from './BlockedNetworks.vue'
import WidgetForm from './WidgetForm.vue'
import WidgetSecrets from './WidgetSecrets.vue'

const { t } = useI18n()
const settings = shallowRef<Schemas['WidgetSettings']>()
const failed = ref(false)
const editing = ref(false)
const copied = ref(false)

async function load() {
  const { data } = await api.GET('/api/greetwell/1/widget/settings').catch(() => ({ data: undefined }))
  if (data) settings.value = data
  failed.value = !data
}
void load()

const snippet = computed(() => {
  const origin = typeof window !== 'undefined' && window.location.origin ? window.location.origin : 'https://greetwell.example.com'
  const compat = settings.value?.intercom_compat ? ' data-compat="intercom"' : ''
  return '<' + 'script src="' + origin + '/widget/loader.js"' + compat + ' async></' + 'script>'
})

async function copySnippet() {
  if (!navigator.clipboard?.writeText) return
  try {
    await navigator.clipboard.writeText(snippet.value)
    copied.value = true
    setTimeout(() => { copied.value = false }, 2000)
  } catch {
    copied.value = false
  }
}
</script>

<template>
  <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="!settings" />
  <template v-else>
    <section class="flex flex-wrap items-center gap-3 border-y border-hair px-2 py-3">
      <div class="min-w-0 grow basis-60 space-y-1">
        <h2 class="text-base font-bold">{{ t('widget.heading') }}</h2>
        <p data-widget-summary>
          {{ settings.enabled ? t('widget.statusOn') : t('widget.statusOff') }}
          · {{ t(`widget.pos_${settings.position}`) }}
          · {{ settings.accent_color }}
          · {{ settings.languages.join(', ') }}
        </p>
        <p class="text-sm text-muted wrap-anywhere"><bdi>{{ settings.title }}</bdi> — <bdi>{{ settings.greeting }}</bdi></p>
        <p class="text-sm text-muted">
          {{ settings.intercom_compat ? t('widget.intercomOn') : t('widget.intercomOff') }}
          <template v-if="settings.allowed_origins.length">· {{ t('widget.originsCount', { count: settings.allowed_origins.length }) }}</template>
        </p>
        <p v-if="!settings.allowed_origins.length">{{ t('widget.originsAny') }}</p>
      </div>
      <AppButton :aria-label="`${t('action.edit')}: ${t('widget.heading')}`" @click="editing = true">{{ t('action.edit') }}</AppButton>
    </section>

    <section class="mt-4 space-y-2 border-b border-hair px-2 pb-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 class="text-base font-bold">{{ t('widget.embedTitle') }}</h3>
          <p class="text-sm text-muted">{{ t('widget.embedHint') }}</p>
        </div>
        <AppButton @click="copySnippet">{{ copied ? t('widget.copied') : t('widget.copy') }}</AppButton>
      </div>
      <pre class="overflow-x-auto rounded border border-hair bg-surface p-3 text-sm" tabindex="0" :aria-label="t('widget.embedTitle')" data-widget-snippet><code>{{ snippet }}</code></pre>
    </section>

    <section class="mt-4 space-y-2 px-2 pb-4">
      <h3 class="text-base font-bold">{{ t('widget.previewTitle') }}</h3>
      <div class="max-w-sm overflow-hidden rounded-lg border border-hair" :style="{ backgroundColor: settings.background_color, color: contrastInk(settings.background_color) }">
        <div class="px-4 py-3" :style="{ backgroundColor: settings.accent_color, color: contrastInk(settings.accent_color) }">
          <p class="font-bold wrap-anywhere"><bdi>{{ settings.title }}</bdi></p>
          <p class="text-sm opacity-95 wrap-anywhere"><bdi>{{ settings.greeting }}</bdi></p>
        </div>
        <div class="px-4 py-3 text-sm" :style="{ color: mutedInk(settings.background_color) }">{{ t('widget.previewNote') }}</div>
      </div>
    </section>

    <WidgetSecrets />
    <BlockedNetworks />
    <WidgetForm v-model:open="editing" :settings="settings" @saved="load" />
  </template>
</template>
