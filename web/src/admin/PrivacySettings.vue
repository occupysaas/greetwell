<script setup lang="ts">
import { ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import { api, type Schemas } from '../api/client'
import { showTime } from '../contacts/text'
import AppButton from '../ui/AppButton.vue'
import EmptyState from '../ui/EmptyState.vue'
import LoadingSpinner from '../ui/LoadingSpinner.vue'
import RetentionForm from './RetentionForm.vue'

const { t } = useI18n()
const now = shallowRef<Schemas['Retention']>()
const failed = ref(false)
async function load() {
  const { data } = await api.GET('/api/greetwell/1/retention').catch(() => ({ data: undefined }))
  if (data) now.value = data
  failed.value = !data
}
void load()
const editing = ref(false)
</script>

<template>
  <EmptyState v-if="failed" :title="t('error.title')" :text="t('error.text')"><AppButton @click="load">{{ t('error.retry') }}</AppButton></EmptyState>
  <LoadingSpinner v-else-if="!now" />
  <template v-else>
    <section class="flex flex-wrap items-center gap-3 border-y border-hair px-2 py-2">
      <div class="min-w-0 grow basis-60">
        <h2 class="text-base font-bold">{{ t('privacy.keep') }}</h2>
        <p data-retention>{{ now.days === null ? t('privacy.foreverText') : t('privacy.forDays', { count: now.days }) }}</p>
        <p v-if="now.starts" class="font-bold">{{ t('privacy.starts', { time: showTime(now.starts) }) }}</p>
        <p class="text-sm text-muted">{{ t('privacy.text') }}</p>
      </div>
      <AppButton :aria-label="`${t('action.edit')}: ${t('privacy.keep')}`" @click="editing = true">{{ t('action.edit') }}</AppButton>
    </section>
    <RetentionForm v-model:open="editing" :days="now.days" @saved="load" />
  </template>
</template>
